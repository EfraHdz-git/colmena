package main

import (
	"context"
	"testing"
)

func TestRunExitCodes(t *testing.T) {
	cases := []struct {
		args []string
		want int
	}{
		{nil, 0},
		{[]string{"version"}, 0},
		{[]string{"help"}, 0},
		{[]string{"nope"}, 2},
	}
	for _, c := range cases {
		if got := run(context.Background(), c.args); got != c.want {
			t.Errorf("run(%v) = %d, want %d", c.args, got, c.want)
		}
	}
}
