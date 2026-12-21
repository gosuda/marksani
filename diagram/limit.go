package diagram

import "context"

// Limit returns an engine that runs at most n SVG calls at a time. Share
// the returned engine across renderers to share the limit. It panics if
// engine is nil or n is less than one.
func Limit(engine Engine, n int) Engine {
	if engine == nil || n < 1 {
		panic("diagram.Limit requires an engine and a positive limit")
	}
	return &limitedEngine{engine: engine, slots: make(chan struct{}, n)}
}

type limitedEngine struct {
	engine Engine
	slots  chan struct{}
}

func (e *limitedEngine) SVG(ctx context.Context, source []byte) ([]byte, error) {
	select {
	case <-ctx.Done():
		return nil, cancellation(ctx)
	case e.slots <- struct{}{}:
	}
	// The worker owns the slot even if Render has already returned.
	defer func() { <-e.slots }()
	// Both select cases can be ready at once.
	if err := cancellation(ctx); err != nil {
		return nil, err
	}
	return e.engine.SVG(ctx, source)
}
