// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"
)

func TestStream(t *testing.T) {
	in := ": patience\n\ndata: {\"choices\":[{\"delta\":{\"reasoning_content\":\"je pense\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"Bon\\u001b[2Jjour\"}}]}\n\ndata: {\"choices\":[]}\n\ndata: [DONE]\n\n"
	var w strings.Builder
	got, err := stream(strings.NewReader(in), &w)
	if err != nil || got != "Bon\x1b[2Jjour" {
		t.Fatalf("%q %v", got, err)
	}
	if w.String() != "[réflexion]\nje pense\n[réponse]\nBon[2Jjour" {
		t.Fatalf("%q", w.String())
	}
	if _, err := stream(strings.NewReader("data: {\"error\":{\"message\":\"panne\"}}\n"), &w); err == nil || err.Error() != "panne" {
		t.Fatal(err)
	}
}
