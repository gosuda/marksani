package marksani_test

import (
	"errors"
	"io"
	"testing"

	"github.com/gosuda/marksani"
)

type armedStore struct {
	data   []byte
	err    error
	armed  bool
	short  bool
	reads  int
	failOn int
}

func (s *armedStore) ReadAt(p []byte, off int64) (int, error) {
	s.reads++
	if s.armed || s.failOn > 0 && s.reads == s.failOn {
		if s.short {
			n := copy(p, s.data[off:])
			if n > 0 {
				n--
			}
			return n, nil
		}
		return 0, s.err
	}
	if off >= int64(len(s.data)) {
		return 0, io.EOF
	}
	n, err := copy(p, s.data[off:]), error(nil)
	if n < len(p) {
		err = io.EOF
	}
	return n, err
}

type matrixSink struct {
	err     error
	armAt   int
	armed   bool
	calls   int
	patches []marksani.Patch
}

func (s *matrixSink) deliver(p marksani.Patch) error {
	s.calls++
	if s.armed || s.armAt > 0 && s.calls == s.armAt {
		return s.err
	}
	s.patches = append(s.patches, p)
	return nil
}

type hostFailureWant struct {
	cause    error
	category error
	other    error
}

type hostRig struct {
	sink  *matrixSink
	store *armedStore
}

func rig(sink *matrixSink, store *armedStore) hostRig {
	return hostRig{sink: sink, store: store}
}

func requireFailureShape(t *testing.T, got error, want hostFailureWant) {
	t.Helper()
	if got == nil {
		t.Fatal("a host failure was ignored")
	}
	if !errors.Is(got, want.category) {
		t.Fatalf("failure %v: want category %v", got, want.category)
	}
	if !errors.Is(got, marksani.ErrFailed) {
		t.Fatalf("failure %v: want ErrFailed", got)
	}
	if errors.Is(got, want.other) {
		t.Fatalf("failure %v: must not wrap other category %v", got, want.other)
	}
	if !errors.Is(got, want.cause) {
		t.Fatalf("failure %v: want cause %v", got, want.cause)
	}
	if errors.Is(got, marksani.ErrFinished) {
		t.Fatalf("failed stream reports ErrFinished: %v", got)
	}
	if !errors.Is(errors.Unwrap(got), want.cause) || !errors.Is(want.cause, errors.Unwrap(got)) {
		t.Fatalf("failure unwraps to %v, want the host error %v itself", errors.Unwrap(got), want.cause)
	}
}

func requireHostFailure(t *testing.T, stream marksani.Stream, got error, want hostFailureWant, rig hostRig) {
	t.Helper()
	requireFailureShape(t, got, want)
	calls, reads, accepted := rig.sink.calls, rig.store.reads, len(rig.sink.patches)
	for name, attempt := range map[string]func() error{
		"Feed(nil)":     func() error { return stream.Feed(nil) },
		"Feed(bytes)":   func() error { return stream.Feed([]byte("too late")) },
		"Preview":       stream.Preview,
		"Finish":        stream.Finish,
		"Finish twice":  stream.Finish,
		"Preview again": stream.Preview,
	} {
		if err := attempt(); !errors.Is(err, got) || !errors.Is(got, err) {
			t.Fatalf("%s after a host failure returned %v, want the identical failure %v", name, err, got)
		}
	}
	if rig.sink.calls != calls || len(rig.sink.patches) != accepted {
		t.Fatalf("delivery continued after a host failure: calls %d->%d, accepted %d->%d", calls, rig.sink.calls, accepted, len(rig.sink.patches))
	}
	if rig.store.reads != reads {
		t.Fatalf("source was read after a host failure: reads %d->%d", reads, rig.store.reads)
	}
}

func requireFinishedIdentity(t *testing.T, stream marksani.Stream, rig hostRig) {
	t.Helper()
	calls, reads := rig.sink.calls, rig.store.reads
	for name, attempt := range map[string]func() error{
		"Feed(nil)":   func() error { return stream.Feed(nil) },
		"Feed(bytes)": func() error { return stream.Feed([]byte("too late")) },
		"Preview":     stream.Preview,
		"Finish":      stream.Finish,
	} {
		err := attempt()
		if !errors.Is(err, marksani.ErrFinished) {
			t.Fatalf("%s after Finish returned %v, want ErrFinished itself", name, err)
		}
		if errors.Is(err, marksani.ErrFailed) {
			t.Fatalf("%s after Finish returned %v, want ErrFinished itself", name, err)
		}
	}
	if rig.sink.calls != calls {
		t.Fatalf("a refused call delivered again: %d->%d calls", calls, rig.sink.calls)
	}
	if rig.store.reads != reads {
		t.Fatalf("a refused call read the source: %d->%d reads", reads, rig.store.reads)
	}
}

func TestSinkFailureMatrix(t *testing.T) {
	busy := errors.New("display busy")
	newStream := func(sink *matrixSink, retained string) (marksani.Stream, *armedStore) {
		store := &armedStore{data: []byte(retained)}
		return marksani.NewStream("matrix", store, sink.deliver), store
	}
	feedOK := func(t *testing.T, s marksani.Stream, text string) {
		t.Helper()
		call(t, "Feed", s.Feed([]byte(text)))
	}

	t.Run("Feed first patch", func(t *testing.T) {
		sink := &matrixSink{err: busy, armAt: 1}
		stream, store := newStream(sink, "# A\n\nlast")
		err := stream.Feed([]byte("# A\n\nlast"))
		requireHostFailure(t, stream, err, hostFailureWant{cause: busy, category: marksani.ErrSink, other: marksani.ErrSource}, rig(sink, store))
	})
	t.Run("Feed later patch", func(t *testing.T) {
		sink := &matrixSink{err: busy, armAt: 2}
		stream, store := newStream(sink, "# A\n\nsecond para\n\nthird")
		feedOK(t, stream, "# A\n\n")
		if len(sink.patches) != 1 {
			t.Fatalf("setup patches = %d, want 1", len(sink.patches))
		}
		err := stream.Feed([]byte("second para\n\nthird"))
		requireHostFailure(t, stream, err, hostFailureWant{cause: busy, category: marksani.ErrSink, other: marksani.ErrSource}, rig(sink, store))
		if len(sink.patches) != 1 {
			t.Fatalf("the failing second patch was accepted: %d patches", len(sink.patches))
		}
	})
	t.Run("Preview first patch", func(t *testing.T) {
		sink := &matrixSink{err: busy, armAt: 1}
		stream, store := newStream(sink, "alpha beta")
		feedOK(t, stream, "alpha beta")
		if sink.calls != 0 {
			t.Fatalf("setup delivered %d patches before Preview", sink.calls)
		}
		err := stream.Preview()
		requireHostFailure(t, stream, err, hostFailureWant{cause: busy, category: marksani.ErrSink, other: marksani.ErrSource}, rig(sink, store))
	})
	t.Run("Preview later patch", func(t *testing.T) {
		sink := &matrixSink{err: busy, armAt: 2}
		stream, store := newStream(sink, "alpha beta gamma")
		feedOK(t, stream, "alpha beta")
		call(t, "Preview", stream.Preview())
		feedOK(t, stream, " gamma")
		err := stream.Preview()
		requireHostFailure(t, stream, err, hostFailureWant{cause: busy, category: marksani.ErrSink, other: marksani.ErrSource}, rig(sink, store))
		if len(sink.patches) != 1 {
			t.Fatalf("accepted patches = %d, want the one before the failure", len(sink.patches))
		}
	})
	t.Run("Finish only patch", func(t *testing.T) {
		sink := &matrixSink{err: busy, armAt: 1}
		stream, store := newStream(sink, "alpha beta")
		feedOK(t, stream, "alpha beta")
		err := stream.Finish()
		requireHostFailure(t, stream, err, hostFailureWant{cause: busy, category: marksani.ErrSink, other: marksani.ErrSource}, rig(sink, store))
	})
	t.Run("Finish later patch", func(t *testing.T) {
		sink := &matrixSink{err: busy, armAt: 2}
		stream, store := newStream(sink, "alpha beta gamma")
		feedOK(t, stream, "alpha beta")
		call(t, "Preview", stream.Preview())
		feedOK(t, stream, " gamma")
		err := stream.Finish()
		requireHostFailure(t, stream, err, hostFailureWant{cause: busy, category: marksani.ErrSink, other: marksani.ErrSource}, rig(sink, store))
		if len(sink.patches) != 1 {
			t.Fatalf("accepted patches = %d, want only the preview", len(sink.patches))
		}
		last := sink.patches[len(sink.patches)-1]
		if last.Final {
			t.Fatal("a delivered preview claimed to be final after the failed Finish")
		}
	})
	t.Run("Finish empty message", func(t *testing.T) {
		sink := &matrixSink{err: busy, armAt: 1}
		stream, store := newStream(sink, "")
		err := stream.Finish()
		requireHostFailure(t, stream, err, hostFailureWant{cause: busy, category: marksani.ErrSink, other: marksani.ErrSource}, rig(sink, store))
	})
}

func TestSourceFailureMatrix(t *testing.T) {
	lost := errors.New("journal truncated")
	newStream := func(store *armedStore, sink *matrixSink) marksani.Stream {
		return marksani.NewStream("matrix", store, sink.deliver)
	}
	feedOK := func(t *testing.T, s marksani.Stream, text string) {
		t.Helper()
		call(t, "Feed", s.Feed([]byte(text)))
	}

	t.Run("Feed first seal", func(t *testing.T) {
		store := &armedStore{err: lost, armed: true}
		sink := &matrixSink{}
		stream := newStream(store, sink)
		err := stream.Feed([]byte("# A\n\nlast"))
		requireHostFailure(t, stream, err, hostFailureWant{cause: lost, category: marksani.ErrSource, other: marksani.ErrSink}, rig(sink, store))
		if sink.calls != 0 {
			t.Fatal("a failed source delivered a patch")
		}
	})
	t.Run("Feed later seal", func(t *testing.T) {
		store := &armedStore{data: []byte("# A\n\nsecond para\n\nthird"), err: lost}
		sink := &matrixSink{}
		stream := newStream(store, sink)
		feedOK(t, stream, "# A\n\n")
		if len(sink.patches) != 1 {
			t.Fatalf("setup patches = %d, want 1", len(sink.patches))
		}
		store.armed = true
		err := stream.Feed([]byte("second para\n\nthird"))
		requireHostFailure(t, stream, err, hostFailureWant{cause: lost, category: marksani.ErrSource, other: marksani.ErrSink}, rig(sink, store))
	})
	t.Run("Preview tail", func(t *testing.T) {
		store := &armedStore{data: []byte("alpha beta"), err: lost}
		sink := &matrixSink{}
		stream := newStream(store, sink)
		feedOK(t, stream, "alpha beta")
		store.armed = true
		err := stream.Preview()
		requireHostFailure(t, stream, err, hostFailureWant{cause: lost, category: marksani.ErrSource, other: marksani.ErrSink}, rig(sink, store))
		if sink.calls != 0 {
			t.Fatal("a failed Preview delivered a patch")
		}
	})
	t.Run("Preview later tail", func(t *testing.T) {
		store := &armedStore{data: []byte("alpha beta gamma"), err: lost}
		sink := &matrixSink{}
		stream := newStream(store, sink)
		feedOK(t, stream, "alpha beta")
		call(t, "Preview", stream.Preview())
		feedOK(t, stream, " gamma")
		store.armed = true
		err := stream.Preview()
		requireHostFailure(t, stream, err, hostFailureWant{cause: lost, category: marksani.ErrSource, other: marksani.ErrSink}, rig(sink, store))
	})
	t.Run("Finish only seal", func(t *testing.T) {
		store := &armedStore{data: []byte("alpha beta"), err: lost}
		sink := &matrixSink{}
		stream := newStream(store, sink)
		feedOK(t, stream, "alpha beta")
		store.armed = true
		err := stream.Finish()
		requireHostFailure(t, stream, err, hostFailureWant{cause: lost, category: marksani.ErrSource, other: marksani.ErrSink}, rig(sink, store))
	})
	t.Run("Finish later seal", func(t *testing.T) {
		store := &armedStore{data: []byte("alpha beta gamma"), err: lost}
		sink := &matrixSink{}
		stream := newStream(store, sink)
		feedOK(t, stream, "alpha beta")
		call(t, "Preview", stream.Preview())
		feedOK(t, stream, " gamma")
		store.armed = true
		err := stream.Finish()
		requireHostFailure(t, stream, err, hostFailureWant{cause: lost, category: marksani.ErrSource, other: marksani.ErrSink}, rig(sink, store))
		if len(sink.patches) != 1 || sink.patches[0].Final {
			t.Fatalf("patches after a failed Finish: %+v", sink.patches)
		}
	})
	t.Run("Preview short read", func(t *testing.T) {
		store := &armedStore{data: []byte("alpha beta"), err: lost}
		sink := &matrixSink{}
		stream := newStream(store, sink)
		feedOK(t, stream, "alpha beta")
		store.armed, store.short = true, true
		err := stream.Preview()
		requireHostFailure(t, stream, err, hostFailureWant{cause: io.ErrUnexpectedEOF, category: marksani.ErrSource, other: marksani.ErrSink}, rig(sink, store))
	})
	t.Run("Feed truncated store EOF", func(t *testing.T) {
		store := &armedStore{data: []byte("# A\n")}
		sink := &matrixSink{}
		stream := newStream(store, sink)
		err := stream.Feed([]byte("# A\n\nlast"))
		if !errors.Is(err, marksani.ErrSource) || !errors.Is(err, io.EOF) {
			t.Fatalf("truncated store returned %v, want ErrSource wrapping EOF", err)
		}
		requireHostFailure(t, stream, err, hostFailureWant{cause: io.EOF, category: marksani.ErrSource, other: marksani.ErrSink}, rig(sink, store))
	})
}

func TestAfterFinishRefusalsIgnoreArmedHosts(t *testing.T) {
	sink := &matrixSink{err: errors.New("late sink failure")}
	store := &armedStore{data: []byte("alpha beta"), err: errors.New("late source failure")}
	stream := marksani.NewStream("matrix", store, sink.deliver)
	call(t, "Feed", stream.Feed([]byte("alpha beta")))
	call(t, "Preview", stream.Preview())
	call(t, "Finish", stream.Finish())
	if !sink.patches[len(sink.patches)-1].Final {
		t.Fatal("setup did not finish")
	}
	sink.armed, store.armed = true, true
	requireFinishedIdentity(t, stream, rig(sink, store))
	if len(sink.patches) != 2 {
		t.Fatalf("accepted patches = %d, want preview and final", len(sink.patches))
	}
}
