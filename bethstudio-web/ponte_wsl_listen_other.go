//go:build !windows

package main

import "context"

func (s *server) runPonteWSL(ctx context.Context) { <-ctx.Done() }

func ponteWSLStatus() (string, string) { return "", "" }

func ponteWSLAction(context.Context, string, string) (bool, string) {
	return false, "só no Windows"
}

func ponteRunningDistros() []string { return nil }
