package graceful

import (
	"context"
	"errors"
	"time"
)

// StartStopper is a component that [Start] can run and shut down.
//
// Start runs the component and blocks until it stops. It should return nil
// when it stopped because Stop was called.
//
// Stop asks the component to finish its in-flight work and stop. It should
// give up and return ctx.Err() once ctx is done.
type StartStopper interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

// DefaultStopTimeout is how long [Start] gives [StartStopper.Stop] to finish
// unless [WithStopTimeout] says otherwise.
const DefaultStopTimeout = 5 * time.Second

type options struct {
	stopTimeout time.Duration
}

// Option configures [Start].
type Option func(*options)

// WithStopTimeout sets how long Stop may take after ctx is cancelled. A
// timeout of zero or less means no deadline: Stop may take as long as it
// needs.
func WithStopTimeout(d time.Duration) Option {
	return func(o *options) {
		o.stopTimeout = d
	}
}

// Start runs s until ctx is cancelled, then stops it. Stop gets a context
// that is not cancelled along with ctx, but that expires after the stop
// timeout ([DefaultStopTimeout] unless set with [WithStopTimeout]).
func Start(ctx context.Context, s StartStopper, opts ...Option) error {
	o := options{stopTimeout: DefaultStopTimeout}
	for _, opt := range opts {
		opt(&o)
	}

	errChan := make(chan error, 1)
	go func() {
		defer close(errChan)
		if err := s.Start(ctx); err != nil {
			errChan <- err
		}
	}()

	select {
	case <-ctx.Done():
		stopCtx, cancel := newStopContext(ctx, o.stopTimeout)
		defer cancel()
		stopErr := s.Stop(stopCtx)
		return errors.Join(<-errChan, stopErr)
	case err := <-errChan:
		return err
	}
}

func newStopContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx = context.WithoutCancel(ctx)
	if timeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, timeout)
}
