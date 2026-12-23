// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package hw

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Le Finder annonce comme disponible la place que macOS retient et dit pouvoir
// rendre. Cette valeur n'est lisible que par une bibliothèque du système ; ce petit
// script la demande.
const askCapacity = `function run(a) {
  ObjC.import('Foundation');
  const v = Ref();
  $.NSURL.fileURLWithPath(a[0]).getResourceValueForKeyError(v, 'NSURLVolumeAvailableCapacityForImportantUsageKey', null);
  return String(ObjC.unwrap(v[0]));
}`

// held donne la place retenue : fichiers déjà supprimés mais gardés par une
// sauvegarde locale, caches du système. 0 si macOS ne le dit pas.
func held(dir string) int64 {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", askCapacity, dir).Output()
	if err != nil {
		return 0
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	if err != nil {
		return 0
	}
	return max(int64(n)-free(dir), 0)
}

// release demande à macOS de rendre n octets sur ses sauvegardes Time Machine
// locales. Celles du disque de sauvegarde ne sont pas touchées.
func release(ctx context.Context, n int64) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	b, err := exec.CommandContext(ctx, "/usr/bin/tmutil", "thinlocalsnapshots", "/", strconv.FormatInt(n, 10), "4").CombinedOutput()
	if err != nil {
		return errors.New("macOS a refusé : " + strings.TrimSpace(string(b[:min(len(b), 300)])))
	}
	return nil
}
