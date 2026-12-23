// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package hw

import "unsafe"

func addr(b []byte) uintptr { return uintptr(unsafe.Pointer(&b[0])) }
