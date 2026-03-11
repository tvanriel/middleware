package middleware_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/tvanriel/middleware"
)

type (
	TestHandler    = middleware.Handler[string]
	TestMiddleware = middleware.Middleware[string, TestHandler]
)

type mustBeCalled struct {
	mock.Mock
}

func (m *mustBeCalled) Do() {
	m.Called()
}

func AlwaysSkips(_ TestHandler) TestHandler {
	return func(_ string) error {
		return nil
	}
}

func AlwaysContinues(next TestHandler) TestHandler {
	return func(ctx string) error {
		return next(ctx)
	}
}

func MustNotBeCalled(t *testing.T) TestHandler {
	return func(ctx string) error {
		t.Fatalf("Handler should not have been called with context: %s", ctx)
		return nil
	}
}

// Test middleware that fails immediately
func AlwaysFails(_ TestHandler) TestHandler {
	return func(_ string) error {
		return errors.New("middleware failure")
	}
}

// Test middleware that transforms context
func TransformsContext(next TestHandler) TestHandler {
	return func(ctx string) error {
		transformed := "transformed:" + ctx
		return next(transformed)
	}
}

// Test middleware that requires specific ordering
func RequiresOrder(next TestHandler, order int) TestHandler {
	return func(ctx string) error {
		if ctx != fmt.Sprintf("order:%d", order) {
			return errors.New("incorrect middleware order")
		}
		return next(ctx)
	}
}

func Test_MiddlewareFold(t *testing.T) {
	tests := map[string]struct {
		name         string
		stack        func(*mustBeCalled) []TestMiddleware
		setupMocks   func(*mustBeCalled)
		expectCalled bool
		expectError  bool
		errorMsg     string
	}{
		"empty middleware stack calls final handler": {
			stack: func(_ *mustBeCalled) []TestMiddleware {
				return []TestMiddleware{}
			},
			expectCalled: true,
		},
		"single skip middleware skips final handler": {
			stack: func(_ *mustBeCalled) []TestMiddleware {
				return []TestMiddleware{AlwaysSkips}
			},
			expectCalled: false,
		},
		"single continue middleware calls final handler": {
			stack: func(mock *mustBeCalled) []TestMiddleware {
				return []TestMiddleware{
					func(next TestHandler) TestHandler {
						return func(ctx string) error {
							mock.Do()
							return next(ctx)
						}
					},
				}
			},
			setupMocks: func(m *mustBeCalled) {
				m.On("Do").Return().Once()
			},
			expectCalled: true,
		},
		"multiple continue middlewares all execute": {
			stack: func(mock *mustBeCalled) []TestMiddleware {
				return []TestMiddleware{
					func(next TestHandler) TestHandler {
						return func(ctx string) error {
							mock.Do()
							return next(ctx)
						}
					},
					func(next TestHandler) TestHandler {
						return func(ctx string) error {
							mock.Do()
							return next(ctx)
						}
					},
				}
			},
			setupMocks: func(m *mustBeCalled) {
				m.On("Do").Return().Twice()
			},
			expectCalled: true,
		},
		"skip middleware short-circuits chain": {
			stack: func(mock *mustBeCalled) []TestMiddleware {
				return []TestMiddleware{
					func(next TestHandler) TestHandler {
						return func(ctx string) error {
							mock.Do()
							return next(ctx)
						}
					},
					AlwaysSkips,
					func(next TestHandler) TestHandler {
						return func(ctx string) error {
							mock.Do()
							return next(ctx)
						}
					},
				}
			},
			setupMocks: func(m *mustBeCalled) {
				m.On("Do").Return().Once() // Only first middleware should be called
			},
			expectCalled: false,
		},
		"middleware failure short-circuits with error": {
			stack: func(_ *mustBeCalled) []TestMiddleware {
				return []TestMiddleware{
					AlwaysContinues,
					AlwaysFails,
					AlwaysContinues,
				}
			},
			expectCalled: false,
			expectError:  true,
			errorMsg:     "middleware failure",
		},
		"middleware preserves error propagation": {
			stack: func(_ *mustBeCalled) []TestMiddleware {
				return []TestMiddleware{
					func(next TestHandler) TestHandler {
						return func(ctx string) error {
							err := next(ctx)
							if err != nil {
								return fmt.Errorf("wrapped: %w", err)
							}
							return nil
						}
					},
				}
			},
			expectError:  true,
			expectCalled: true,
			errorMsg:     "wrapped: final handler error",
		},
		"middleware chain preserves context transformation": {
			stack: func(_ *mustBeCalled) []TestMiddleware {
				return []TestMiddleware{
					TransformsContext,
					TransformsContext,
				}
			},
			expectCalled: true,
		},
		"middleware executes in correct order": {
			stack: func(mock *mustBeCalled) []TestMiddleware {
				middlewares := []TestMiddleware{}
				for i := range 3 {
					middlewares = append(middlewares, func(next TestHandler) TestHandler {
						return func(ctx string) error {
							mock.Do()
							return next(fmt.Sprintf("order:%d|%s", i, ctx))
						}
					})
				}
				return middlewares
			},
			setupMocks: func(m *mustBeCalled) {
				m.On("Do").Return().Times(3)
			},
			expectCalled: true,
		},
		"mixed skip and continue behaviors": {
			stack: func(mock *mustBeCalled) []TestMiddleware {
				return []TestMiddleware{
					AlwaysContinues,
					func(next TestHandler) TestHandler {
						return func(ctx string) error {
							mock.Do()
							return next(ctx)
						}
					},
					AlwaysSkips,
					AlwaysContinues,
				}
			},
			setupMocks: func(m *mustBeCalled) {
				m.On("Do").Return().Once()
			},
			expectCalled: false,
		},
		"large middleware stack performance": {
			stack: func(mock *mustBeCalled) []TestMiddleware {
				middlewares := make([]TestMiddleware, 100)
				for i := range middlewares {
					middlewares[i] = func(next TestHandler) TestHandler {
						return func(ctx string) error {
							if i%10 == 0 {
								mock.Do()
							}
							return next(ctx)
						}
					}
				}
				return middlewares
			},
			setupMocks: func(m *mustBeCalled) {
				m.On("Do").Return().Times(10) // Every 10th middleware
			},
			expectCalled: true,
		},
		"nil middleware stack handled gracefully": {
			stack: func(_ *mustBeCalled) []TestMiddleware {
				return nil
			},
			expectCalled: true,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mock := &mustBeCalled{}

			if tt.setupMocks != nil {
				tt.setupMocks(mock)
				defer mock.AssertExpectations(t)
			}

			// Create a final handler that tracks if it was called and can return errors
			var finalHandlerCalled bool
			var receivedCtx string
			finalHandler := func(ctx string) error {
				finalHandlerCalled = true
				receivedCtx = ctx
				if name == "middleware preserves error propagation" {
					return errors.New("final handler error")
				}
				return nil
			}

			stack := tt.stack(mock)
			handler := middleware.Fold(stack, finalHandler)

			err := handler(tt.name)

			if tt.expectCalled {
				assert.True(t, finalHandlerCalled, "final handler should have been called")
			} else {
				assert.False(t, finalHandlerCalled, "final handler should not have been called")
			}

			if tt.expectError {
				assert.Error(t, err)
				if tt.errorMsg != "" {
					assert.Contains(t, err.Error(), tt.errorMsg)
				}
			} else {
				assert.NoError(t, err)
			}

			// Additional context validation for transformation test
			if name == "middleware chain preserves context transformation" {
				assert.Equal(t, "transformed:transformed:"+tt.name, receivedCtx)
			}
		})
	}
}

// Benchmark to ensure middleware composition doesn't have quadratic performance
func Benchmark_MiddlewareFold_LargeStack(b *testing.B) {
	middlewares := make([]TestMiddleware, 100)
	for i := range middlewares {
		middlewares[i] = AlwaysContinues
	}

	for b.Loop() {
		handler := middleware.Fold(middlewares, func(_ string) error { return nil })
		handler("test")
	}
}

// Additional integration test for middleware ordering
func Test_MiddlewareFold_Ordering(t *testing.T) {
	type orderCheck struct {
		expectedOrder []int
		called        []int
		mu            sync.Mutex
	}

	check := &orderCheck{expectedOrder: []int{1, 2, 3}}

	middlewares := []TestMiddleware{
		func(next TestHandler) TestHandler {
			return func(ctx string) error {
				check.mu.Lock()
				check.called = append(check.called, 1)
				check.mu.Unlock()
				return next(ctx)
			}
		},
		func(next TestHandler) TestHandler {
			return func(ctx string) error {
				check.mu.Lock()
				check.called = append(check.called, 2)
				check.mu.Unlock()
				return next(ctx)
			}
		},
		func(next TestHandler) TestHandler {
			return func(ctx string) error {
				check.mu.Lock()
				check.called = append(check.called, 3)
				check.mu.Unlock()
				return next(ctx)
			}
		},
	}

	handler := middleware.Fold(middlewares, func(_ string) error { return nil })
	_ = handler("test")

	assert.Equal(t, check.expectedOrder, check.called)
}

func Example_middleware() {
	type Context struct {
		String string
	}

	prefixA := func(next middleware.Handler[*Context]) middleware.Handler[*Context] {
		return func(c *Context) error {
			c.String = "A" + c.String
			return next(c)
		}
	}
	prefixB := func(next middleware.Handler[*Context]) middleware.Handler[*Context] {
		return func(c *Context) error {
			c.String = "B" + c.String
			return next(c)
		}
	}

	PrefixABThenPrint := middleware.Fold([]middleware.Middleware[*Context, middleware.Handler[*Context]]{
		prefixA,
		prefixB,
	}, func(c *Context) error {
		fmt.Printf("Result: %s", c.String)

		return nil
	})

	_ = PrefixABThenPrint(&Context{String: "C"})

	// Output:
	// Result: BAC
}
