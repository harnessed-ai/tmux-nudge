package main

import "testing"

func TestParseMachines(t *testing.T) {
	got := parseMachines("mini nas=root@10.0.0.5, tower  mini root@box.lan")
	want := []machineSpec{{"mini", "mini"}, {"nas", "root@10.0.0.5"}, {"tower", "tower"}, {"box", "root@box.lan"}}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %v want %v", i, got[i], want[i])
		}
	}
}

func TestShortHost(t *testing.T) {
	for in, want := range map[string]string{"mini": "mini", "root@mini.local": "mini", "10.0.0.5": "10.0.0.5", "me@10.0.0.2": "10.0.0.2"} {
		if got := shortHost(in); got != want {
			t.Errorf("shortHost(%q) = %q, want %q", in, got, want)
		}
	}
}
