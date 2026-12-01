package main

import "testing"

func TestBuildServer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("FATSECRET_CLIENT_ID", "")
	t.Setenv("FATSECRET_CLIENT_SECRET", "")
	t.Setenv("FATSECRET_CONSUMER_SECRET", "")

	s := buildServer()
	if s == nil || s.MCP() == nil {
		t.Fatal("buildServer returned an incomplete server")
	}
}
