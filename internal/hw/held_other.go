// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin

package hw

import (
	"context"
	"errors"
)

func held(string) int64 { return 0 }
func release(context.Context, int64) error {
	return errors.New("Ce système rend tout de suite la place des fichiers supprimés.")
}
