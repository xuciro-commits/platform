package transport

import (
	"context"
	"log"
	"net"
	"net/http"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"
)

type shutdownStreamKey struct{}

const shutdownStreamShards = 64

type shutdownStreams struct {
	ch [shutdownStreamShards]chan struct{}
	rr atomic.Uint64
}

func newShutdownStreams() *shutdownStreams {
	s := &shutdownStreams{}
	for i := range s.ch {
		s.ch[i] = make(chan struct{})
	}
	return s
}

func (s *shutdownStreams) closeAll() {
	for i := range s.ch {
		close(s.ch[i])
	}
}

func streamClosing(r *http.Request) <-chan struct{} {
	s, _ := r.Context().Value(shutdownStreamKey{}).(*shutdownStreams)
	if s != nil {
		return s.ch[s.rr.Add(1)&(shutdownStreamShards-1)]
	}
	closing, _ := r.Context().Value(shutdownStreamKey{}).(<-chan struct{})
	return closing
}

func Serve(ctx context.Context, addr string, handler http.Handler, atExit func(context.Context) error) error {
	closing := newShutdownStreams()
	server := &http.Server{
		Addr:    addr,
		Handler: handler,
		BaseContext: func(net.Listener) context.Context {
			return context.WithValue(context.WithoutCancel(ctx), shutdownStreamKey{}, closing)
		},
	}
	server.RegisterOnShutdown(closing.closeAll)
	stop, cancel := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Printf("host on http://%s", addr)
	select {
	case err := <-failed:
		return err
	case <-stop.Done():
	}
	shutdown, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer done()
	if err := server.Shutdown(shutdown); err != nil {
		return err
	}
	return atExit(shutdown)
}
