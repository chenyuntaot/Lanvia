//go:build !linux

package main

import "context"

func (a app) platformCommand(context.Context, []string) (bool, error) {
	return false, nil
}
