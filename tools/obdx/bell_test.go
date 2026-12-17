package main

import "testing"

func TestBellWanted(t *testing.T) {
	cases := []struct {
		flag bool
		env  string
		tty  bool
		want bool
	}{
		{false, "", true, true},
		{true, "", true, false},
		{false, "1", true, false},
		{false, "", false, false},
	}
	for _, c := range cases {
		if got := bellWanted(c.flag, c.env, c.tty); got != c.want {
			t.Errorf("bellWanted(%v,%q,%v) = %v, want %v", c.flag, c.env, c.tty, got, c.want)
		}
	}
	bellEnabled = false
	Bell() // must not write or panic when off
}
