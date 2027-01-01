package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestASilentGatewayRestartsOnlyAfterThreeSilencesInARow(t *testing.T) {
	answers, asked := []int{503, 503, 200, 503, 503, 503}, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(answers[min(asked, len(answers)-1)])
		asked++
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	restarted := false
	watchSelf(ctx, server.URL, time.Millisecond, time.Second, func() { restarted = true })
	if !restarted || asked != len(answers) {
		t.Fatalf("relancée %v après %d sondes", restarted, asked)
	}
}
