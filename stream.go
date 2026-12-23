package marksani

import (
	"errors"
	"io"
	"strconv"

	"github.com/gosuda/marksani/internal/commit"
	"github.com/gosuda/marksani/internal/grammar"
)

// DialectRevision identifies the interpretation of source bytes, not the Go
// API. It changes whenever a role, limit, grade or reading rule changes.
const DialectRevision = 1

// Use errors.Is to tell the end of a stream from a failure. ErrSource and
// ErrSink also match ErrFailed. A host failure unwraps to the error the host
// returned. Every call after a failure returns that same failure.
var (
	ErrFinished = errors.New("marksani: stream finished")
	ErrFailed   = errors.New("marksani: stream failed")
	ErrSource   = error(hostFailure("marksani: source failure"))
	ErrSink     = error(hostFailure("marksani: sink failure"))
)

// SourceStore reads the original message by byte offset. The host retains
// each chunk before it feeds the chunk and keeps the bytes readable for the
// life of the stream and for later copy operations.
type SourceStore interface {
	io.ReaderAt
}

// Sink accepts one patch synchronously. Return nil only after accepting the
// whole patch. An error stops delivery and is not retried.
type Sink func(Patch) error

// Stream receives the bytes of one message. It has one writer: no two of its
// methods may run at the same time and the sink must not call them.
type Stream interface {
	// Feed consumes the next chunk of the message. A chunk may hold any
	// bytes, including part of a UTF-8 sequence or of a CRLF ending. An
	// empty chunk does nothing.
	Feed(p []byte) error
	// Preview publishes the live tail built from every byte fed so far. It
	// delivers nothing when the last patch already covers every fed byte. A
	// Feed that seals can publish a patch that stops short of the last fed
	// byte, and a Preview with no byte fed since then publishes the rest.
	Preview() error
	// Finish ends the message after the bytes fed so far.
	Finish() error
}

// NewStream starts the stream of one message. generation names the message
// in every patch; use a fresh one for each message or replacement. source
// holds the original bytes. sink receives each patch before the call that
// produced it returns. Pass no Options or one; NewStream panics on more.
func NewStream(generation string, source SourceStore, sink Sink, options ...Options) Stream {
	if len(options) > 1 {
		panic("marksani: NewStream takes at most one Options")
	}
	s := &stream{generation: generation, source: source, sink: sink}
	if len(options) == 1 {
		s.options = options[0]
	}
	s.scanner.Math = grammar.DisplayMath{}
	return s
}

type stream struct {
	generation string
	source     SourceStore
	sink       Sink
	options    Options
	scanner    commit.Scanner
	out        []Block
	broken     error
	held       []piece
	carry      commit.Mode
	sealed     int
	end        int
	tailBase   int
	tailCache  []byte
	through    int
	disputed   bool
	revision   uint64
	terminal   error
}

func (s *stream) Feed(p []byte) error {
	if s.terminal != nil {
		return s.terminal
	}
	s.end += len(p)
	s.scanner.Feed(p, s.collect)
	sealed, err := s.drain()
	if err != nil {
		return s.fail(err)
	}
	if len(sealed) == 0 {
		return nil
	}
	tail, err := s.tail(s.through)
	if err != nil {
		return s.fail(err)
	}
	return s.deliver(Patch{Through: max(s.through, s.sealed), Sealed: sealed, Tail: tail})
}

func (s *stream) Preview() error {
	if s.terminal != nil {
		return s.terminal
	}
	if s.through == s.end {
		return nil
	}
	tail, err := s.tail(s.end)
	if err != nil {
		return s.fail(err)
	}
	return s.deliver(Patch{Through: s.end, Tail: tail})
}

func (s *stream) Finish() error {
	if s.terminal != nil {
		return s.terminal
	}
	s.scanner.Finish(s.collect)
	sealed, err := s.drain()
	if err != nil {
		return s.fail(err)
	}
	if err := s.deliver(Patch{Through: s.end, Sealed: sealed, Final: true}); err != nil {
		return err
	}
	s.terminal = ErrFinished
	return nil
}

func (s *stream) identify(blocks []Block) []Block {
	for i := range blocks {
		blocks[i].ID = s.generation + "#" + strconv.Itoa(blocks[i].Span.Start)
	}
	return blocks
}

func (s *stream) deliver(patch Patch) error {
	patch.Generation, patch.Base, patch.Revision = s.generation, s.revision, s.revision+1
	if err := s.sink(patch); err != nil {
		return s.fail(&failure{ErrSink, err})
	}
	s.revision, s.through = patch.Revision, patch.Through
	return nil
}

func (s *stream) fail(err error) error {
	s.terminal = err
	return err
}

func (s *stream) read(from, to int) ([]byte, error) {
	buf := make([]byte, to-from)
	n, err := s.source.ReadAt(buf, int64(from))
	if n < len(buf) {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return nil, &failure{ErrSource, err}
	}
	return buf, nil
}

type hostFailure string

func (f hostFailure) Error() string {
	return string(f)
}

func (hostFailure) Is(target error) bool {
	return target == ErrFailed
}

type failure struct {
	category error
	cause    error
}

func (f *failure) Error() string {
	return f.category.Error() + ": " + f.cause.Error()
}

func (f *failure) Unwrap() error {
	return f.cause
}

func (f *failure) Is(target error) bool {
	return target == f.category || target == ErrFailed
}
