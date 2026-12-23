package main

import (
	"net"
	"testing"
)

func TestFree(t *testing.T) {
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, taken, _ := net.SplitHostPort(l.Addr().String())
	if _, err := free(t.Context(), taken, ""); err == nil {
		t.Errorf("port %s is free while another program listens on every address", taken)
	}
	if got, err := free(t.Context(), "", taken); err != nil || got == taken || got == "0" {
		t.Errorf("instead of the usual port it answers %q, %v", got, err)
	}
}
