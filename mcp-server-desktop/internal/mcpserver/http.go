package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type HTTPStatus struct {
	Running   bool   `json:"running"`
	Port      int    `json:"port"`
	URL       string `json:"url"`
	LastError string `json:"lastError"`
}

func (s *Service) Status() HTTPStatus {
	s.httpMu.Lock()
	defer s.httpMu.Unlock()
	return s.httpStatus
}

func (s *Service) StartHTTP(port int) error {
	s.httpMu.Lock()
	if s.httpStatus.Running && s.httpStatus.Port == port && port != 0 {
		s.httpMu.Unlock()
		return nil
	}
	prevStop := s.httpStop
	s.httpStop = nil
	s.httpStatus.Running = false
	s.httpMu.Unlock()

	if prevStop != nil {
		_ = prevStop(context.Background())
	}

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		s.httpMu.Lock()
		s.httpStatus.Running = false
		s.httpStatus.LastError = fmt.Sprintf("端口 %d 启动失败: %v", port, err)
		s.httpMu.Unlock()
		return err
	}

	actualPort := ln.Addr().(*net.TCPAddr).Port
	mcpSrv := s.NewMCPServer(false)
	handler := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return mcpSrv
	}, nil)

	mux := http.NewServeMux()
	mux.Handle("/mcp", handler)
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	httpSrv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		if serveErr := httpSrv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			s.httpMu.Lock()
			s.httpStatus.Running = false
			s.httpStatus.LastError = serveErr.Error()
			s.httpMu.Unlock()
		}
	}()

	stopFn := func(ctx context.Context) error {
		shutCtx, cancel := context.WithTimeout(ctx, 1*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutCtx); err != nil {
			return httpSrv.Close()
		}
		return nil
	}

	s.httpMu.Lock()
	s.httpStop = stopFn
	s.httpStatus = HTTPStatus{
		Running:   true,
		Port:      actualPort,
		URL:       fmt.Sprintf("http://127.0.0.1:%d/mcp", actualPort),
		LastError: "",
	}
	s.httpMu.Unlock()
	return nil
}

func (s *Service) StopHTTP(ctx context.Context) error {
	s.httpMu.Lock()
	stop := s.httpStop
	s.httpStop = nil
	s.httpStatus.Running = false
	s.httpMu.Unlock()

	if stop == nil {
		return nil
	}
	return stop(ctx)
}
