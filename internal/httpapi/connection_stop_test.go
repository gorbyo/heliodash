// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// waitingTester is a connection test that goes on until it is stopped.
type waitingTester struct{ started, stopped chan struct{} }

func (w waitingTester) TestConnection(ctx context.Context, _ ConnectionTest) (ConnectionReport, error) {
	close(w.started)
	<-ctx.Done()
	close(w.stopped)
	return ConnectionReport{}, ctx.Err()
}

func TestAClosedRequestStopsTheConnectionTest(t *testing.T) {
	tester := waitingTester{make(chan struct{}), make(chan struct{})}
	h := (&Handler{}).WithConnectionTester(tester)
	server := httptest.NewServer(http.HandlerFunc(h.handleTestConnection))
	defer server.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, strings.NewReader(`{"bus":{"id":"main"}}`))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		<-tester.started
		cancel()
	}()
	if response, err := http.DefaultClient.Do(request); err == nil {
		response.Body.Close()
		t.Fatal("the request was answered")
	}
	select {
	case <-tester.stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the test goes on after its request was closed")
	}
}
