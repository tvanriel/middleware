package middleware_test

import (
	"github.com/tvanriel/middleware"
	"testing"

	"github.com/stretchr/testify/mock"
)


type (
	TestHandler = middleware.Handler[string]
	TestMiddleware = middleware.Middleware[string, TestHandler]
)


type mustBeCalled struct {
	mock.Mock
}

func (m mustBeCalled) Do() {
	m.Mock.Called()
}

func AlwaysSkips(_ TestHandler) TestHandler {
	return func (_ string) error  {
		return nil
	}
}

func AlwaysContinues(next TestHandler) TestHandler {
	return func (ctx string) error  {
		return next(ctx)
	}
}

func MustNotBeCalled(t *testing.T) TestHandler {
	return func (ctx string) error {
		t.FailNow()

		return nil
	}
}

func Test_MiddlewareFold(t *testing.T) {
	tests := map[string]struct{
		Stack func(mustBeCalled) []TestMiddleware
	}{

	}

	for name, tt := range tests {
		t.Run(name, func (t *testing.T)  {

			mock := mustBeCalled{}
			stack := tt.Stack(mock)

			handler := middleware.Fold(stack, func (_ string) error  {
				return nil
			})
			handler(name)
			
		})
	}

}


