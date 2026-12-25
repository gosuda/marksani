package marksani

import "bytes"

type BlockStream struct {
	input
	sealed []Block
}

func Blocks(src []byte) []Block {
	s := BlockStream{source: bytes.Clone(src)}
	s.scan(0, s.commit)
	return s.Finish().Sealed
}

func PreviewBlocks(src []byte) []Block {
	s := BlockStream{source: bytes.Clone(src)}
	s.scan(0, s.commit)
	patch := s.Preview()
	return append(patch.Sealed, patch.Tail...)
}

func (s *BlockStream) Write(p []byte) (int, error) {
	return s.write(p, s.commit)
}

func (s *BlockStream) commit(part region) {
	s.sealed = part.appendBlocks(s.sealed)
}

func (s *BlockStream) Preview() Patch {
	end := len(s.source)
	patch := Patch{Sealed: s.sealed, Tail: s.tail().appendBlocks(nil), Through: end, Final: s.final}
	s.sealed = nil
	return patch
}

func (s *BlockStream) Finish() Patch {
	s.finish(s.commit)
	return s.Preview()
}
