package marksani

import "bytes"

type BlockStream struct {
	input
	sealed []Block
}

func Blocks(src []byte) []Block {
	s := BlockStream{input: input{source: bytes.Clone(src)}}
	s.scan(0, s.commit)
	return s.Finish().Sealed
}

func (s *BlockStream) Write(p []byte) (int, error) {
	return s.write(p, s.commit)
}

func (s *BlockStream) lineBoundary(at int) int {
	if at > 0 && at < len(s.source) && s.source[at-1] == '\r' && s.source[at] == '\n' {
		return at - 1
	}
	return at
}

func (s *BlockStream) project(dst []Block, part region) []Block {
	start := s.lineBoundary(part.base)
	end := s.lineBoundary(part.base + len(part.raw))
	part.raw, part.base = s.source[start:end], start
	return part.appendBlocks(dst)
}

func (s *BlockStream) commit(part region) {
	s.sealed = s.project(s.sealed, part)
}

func (s *BlockStream) Preview() Patch {
	end := len(s.source)
	patch := Patch{Sealed: s.sealed, Tail: s.project(nil, s.pending(end)), Through: end, Final: s.final}
	s.sealed = nil
	return patch
}

func (s *BlockStream) Finish() Patch {
	s.finish(s.commit)
	return s.Preview()
}
