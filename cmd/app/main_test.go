package main

import "testing"

func TestValidateListenAddr(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:8088", "localhost:8088", "[::1]:8088", "127.0.0.2:0"} {
		if err := validateListenAddr(ok); err != nil {
			t.Errorf("%s rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"0.0.0.0:8088", ":8088", "192.168.1.5:8088", "example.com:8088", "127.0.0.1"} {
		if err := validateListenAddr(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestResolveInputPrecedence(t *testing.T) {
	cases := []struct {
		src, corpus, input string
		want               string
		force              bool
	}{
		{"", "", "", ".", false},
		{"a", "b", "c", "a", true},
		{"", "b", "c", "b", false},
		{"", "", "c", "c", false},
	}
	for _, tc := range cases {
		got, force := resolveInput(tc.src, tc.corpus, tc.input)
		if got != tc.want || force != tc.force {
			t.Errorf("resolveInput(%q,%q,%q) = %q,%v want %q,%v", tc.src, tc.corpus, tc.input, got, force, tc.want, tc.force)
		}
	}
}
