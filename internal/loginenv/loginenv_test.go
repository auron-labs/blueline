package loginenv

import "testing"

func TestParseIgnoresShellNoise(t *testing.T) {
	out := []byte("motd banner\n" + startMarker + "PATH=/opt/homebrew/bin:/usr/bin\x00LANG=en_AU.UTF-8\x00MULTI=a\nb\x00" + endMarker + "logout noise\n")
	env := Parse(out)
	if env["PATH"] != "/opt/homebrew/bin:/usr/bin" || env["LANG"] != "en_AU.UTF-8" || env["MULTI"] != "a\nb" || len(env) != 3 {
		t.Fatalf("got %v", env)
	}
}

func TestParseWithoutMarkers(t *testing.T) {
	if env := Parse([]byte("PATH=/x\x00")); len(env) != 0 {
		t.Fatalf("got %v", env)
	}
	if env := Parse([]byte(startMarker + "PATH=/x\x00")); len(env) != 0 {
		t.Fatalf("unterminated block: %v", env)
	}
}
