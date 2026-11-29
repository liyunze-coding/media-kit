package config

import "testing"

func TestParseEnvLine(t *testing.T) {
	tests := []struct {
		line    string
		wantKey string
		wantVal string
		wantOK  bool
	}{
		{"# comment", "", "", false},
		{"   ", "", "", false},
		{"ADMIN_PASSWORD='p@$$w0rd!'", "ADMIN_PASSWORD", "p@$$w0rd!", true},
		{`export FOO="hello\nworld"`, "FOO", "hello\nworld", true},
		{"BAR=baz # inline comment", "BAR", "baz", true},
		{"BAZ=foo#notcomment", "BAZ", "foo#notcomment", true},
	}

	for _, tc := range tests {
		k, v, ok := parseEnvLine(tc.line)
		if ok != tc.wantOK || k != tc.wantKey || v != tc.wantVal {
			t.Fatalf("parseEnvLine(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.line, k, v, ok, tc.wantKey, tc.wantVal, tc.wantOK)
		}
	}
}
