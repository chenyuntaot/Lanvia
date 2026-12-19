//go:build !darwin

package tunnel

import (
	"context"
	"errors"
)

func RunHelper(context.Context, []string) error {
	return errors.New("unsupported network helper")
}
