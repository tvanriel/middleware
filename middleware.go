package middleware

type (
	Handler[C any]                  func(ctx C) error
	Middleware[C any, H Handler[C]] func(next H) H
)

// Fold takes a list of middleware and a handler which applies the middleware and makes it look like a single handler.
func Fold[C any, H Handler[C], M Middleware[C, H]](ms []M, final H) H {
	// Start with the final handler
	h := final
	// Wrap it with middleware in reverse order
	for i := len(ms) - 1; i >= 0; i-- {
		h = ms[i](h)
	}
	return h
}
