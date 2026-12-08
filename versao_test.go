package main

import "testing"

func TestMaisNova(t *testing.T) {
	casos := []struct {
		a, b string
		quer bool
	}{{"1.3.0", "1.2.0", true}, {"1.10.0", "1.9.9", true}, {"1.2.0", "1.2.0", false}, {"1.2", "1.2.1", false}, {"2.0.0", "1.99.99", true}}
	for _, c := range casos {
		if maisNova(c.a, c.b) != c.quer {
			t.Errorf("maisNova(%s, %s) != %v", c.a, c.b, c.quer)
		}
	}
}
