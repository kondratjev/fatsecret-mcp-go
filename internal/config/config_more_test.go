package config

import "testing"

func TestClearAllTokens(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := Save(map[string]string{
		"clientId": "id", "clientSecret": "cs", "consumerSecret": "cs2",
	}); err != nil {
		t.Fatal(err)
	}
	if err := SaveProfileTokens("", ProfileTokens{AccessToken: "at", AccessTokenSecret: "as"}); err != nil {
		t.Fatal(err)
	}
	if err := SaveProfileTokens("alice", ProfileTokens{AccessToken: "aat", AccessTokenSecret: "aas"}); err != nil {
		t.Fatal(err)
	}

	if err := ClearAllTokens(); err != nil {
		t.Fatal(err)
	}
	cfg := Resolve()
	if cfg.ClientID != "id" || cfg.ClientSecret != "cs" || cfg.ConsumerSecret != "cs2" {
		t.Fatalf("API credentials must survive: %+v", cfg)
	}
	if cfg.AccessToken != "" || cfg.AccessTokenSecret != "" {
		t.Fatalf("default tokens survived: %+v", cfg)
	}
	if len(cfg.Profiles) != 0 {
		t.Fatalf("profile tokens survived: %+v", cfg.Profiles)
	}
}
