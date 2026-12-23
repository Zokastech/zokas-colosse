// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"strings"
	"testing"
)

func TestExplain(t *testing.T) {
	err := explain([]string{"0.00.02 I srv load_model: loading", "0.00.113.095 E llama_init_from_model: failed to initialize the context: dflash requires ctx_other to be set (this warning is normal during memory fitting)", "0.00.213.056 E srv  server_run_i: exiting due to model loading error"}, nil)
	if s := err.Error(); !strings.HasSuffix(s, "dflash requires ctx_other to be set") {
		t.Fatal(s)
	}
}
