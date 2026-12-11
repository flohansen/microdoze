package graceful

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestStart(t *testing.T) {
	tests := []struct {
		name         string
		ctx          context.Context
		startStopper *mockStartStopper
		wantErr      *string
	}{
		{
			name:         "cancelled context",
			ctx:          newCancelledContext(t),
			startStopper: newBlockingStartStopper(nil),
			wantErr:      nil,
		},
		{
			name:         "stop error is returned",
			ctx:          newCancelledContext(t),
			startStopper: newBlockingStartStopper(errors.New("stop failed")),
			wantErr:      new("stop failed"),
		},
		{
			name: "start error is returned without stopping",
			ctx:  t.Context(),
			startStopper: func() *mockStartStopper {
				// No Stop expectation: an unexpected Stop call fails the test.
				s := new(mockStartStopper)
				s.On("Start", mock.Anything).
					Return(errors.New("start failed"))
				return s
			}(),
			wantErr: new("start failed"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			// act
			err := Start(tt.ctx, tt.startStopper)

			// assert
			if tt.wantErr != nil {
				assert.ErrorContains(t, err, *tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
			tt.startStopper.AssertExpectations(t)
		})
	}
}

func TestStart_StopsOnlyAfterContextCancelled(t *testing.T) {
	// arrange
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	started := make(chan struct{})
	stopped := make(chan struct{})

	s := new(mockStartStopper)
	// Start blocks until Stop is called, like http.Server.ListenAndServe.
	s.On("Start", mock.Anything).
		Run(func(mock.Arguments) {
			close(started)
			<-stopped
		}).
		Return(nil)
	s.On("Stop", mock.Anything).
		Run(func(mock.Arguments) { close(stopped) }).
		Return(nil)

	errCh := make(chan error, 1)

	// act
	go func() { errCh <- Start(ctx, s) }()

	// assert
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("expected Start to be called")
	}

	select {
	case <-stopped:
		t.Fatal("expected Stop not to be called before the context is cancelled")
	case err := <-errCh:
		t.Fatalf("expected Start to block until the context is cancelled, returned %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	cancel()

	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("expected Stop to be called after the context is cancelled")
	}

	select {
	case err := <-errCh:
		assert.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("expected Start to return after Stop")
	}
	s.AssertExpectations(t)
}

func TestStart_StopTimeout(t *testing.T) {
	tests := []struct {
		name         string
		opts         []Option
		wantDeadline bool
		wantTimeout  time.Duration
	}{
		{
			name:         "default timeout",
			opts:         nil,
			wantDeadline: true,
			wantTimeout:  DefaultStopTimeout,
		},
		{
			name:         "custom timeout",
			opts:         []Option{WithStopTimeout(30 * time.Second)},
			wantDeadline: true,
			wantTimeout:  30 * time.Second,
		},
		{
			name:         "zero timeout means no deadline",
			opts:         []Option{WithStopTimeout(0)},
			wantDeadline: false,
		},
		{
			name:         "negative timeout means no deadline",
			opts:         []Option{WithStopTimeout(-time.Second)},
			wantDeadline: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			stopped := make(chan struct{})
			var stopCtx context.Context
			s := new(mockStartStopper)
			s.On("Start", mock.Anything).
				Run(func(mock.Arguments) { <-stopped }).
				Return(nil)
			s.On("Stop", mock.Anything).
				Run(func(args mock.Arguments) {
					stopCtx = args.Get(0).(context.Context)
					close(stopped)
				}).
				Return(nil)

			// act
			calledAt := time.Now()
			err := Start(newCancelledContext(t), s, tt.opts...)

			// assert
			assert.NoError(t, err)
			s.AssertExpectations(t)
			if !assert.NotNil(t, stopCtx) {
				return
			}
			deadline, ok := stopCtx.Deadline()
			assert.Equal(t, tt.wantDeadline, ok)
			if tt.wantDeadline {
				assert.WithinDuration(t, calledAt.Add(tt.wantTimeout), deadline, time.Second)
			}
		})
	}
}

func TestStart_StopContextNotCancelled(t *testing.T) {
	// arrange
	stopped := make(chan struct{})
	var stopCtxErr error
	s := new(mockStartStopper)
	s.On("Start", mock.Anything).
		Run(func(mock.Arguments) { <-stopped }).
		Return(nil)
	s.On("Stop", mock.Anything).
		Run(func(args mock.Arguments) {
			stopCtxErr = args.Get(0).(context.Context).Err()
			close(stopped)
		}).
		Return(nil)

	// act
	err := Start(newCancelledContext(t), s)

	// assert
	assert.NoError(t, err)
	assert.NoError(t, stopCtxErr, "expected Stop to get a context that is not already done")
	s.AssertExpectations(t)
}

type mockStartStopper struct {
	mock.Mock
}

func (f *mockStartStopper) Start(ctx context.Context) error {
	args := f.Called(ctx)
	return args.Error(0)
}

func (f *mockStartStopper) Stop(ctx context.Context) error {
	args := f.Called(ctx)
	return args.Error(0)
}

// newBlockingStartStopper returns a mock whose Start blocks until Stop is
// called, like http.Server.ListenAndServe. Stop returns stopErr.
func newBlockingStartStopper(stopErr error) *mockStartStopper {
	stopped := make(chan struct{})
	s := new(mockStartStopper)
	s.On("Start", mock.Anything).
		Run(func(mock.Arguments) { <-stopped }).
		Return(nil)
	s.On("Stop", mock.Anything).
		Run(func(mock.Arguments) { close(stopped) }).
		Return(stopErr)
	return s
}

func newCancelledContext(t testing.TB) context.Context {
	t.Helper()
	context, cancel := context.WithCancel(t.Context())
	cancel()
	return context
}
