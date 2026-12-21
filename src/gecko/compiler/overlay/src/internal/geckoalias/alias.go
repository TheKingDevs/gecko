// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package geckoalias

/**
 * This file applies the manifest import map and source-root short imports
 * without generating Go source text for the user program. The map is read once
 * from GECKO_IMPORT_ALIASES by the processes that need to agree: cmd/compile's
 * parser, go/parser and cmd/go's import scanner. Non-Gecko files and unmapped
 * paths are left untouched.
 */

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

var (
	aliasOnce sync.Once
	resolvedAliases map[string]string
)

/**
 * buildMetadataValue returns one value of the driver's build
 * metadata file (GECKO_BUILD_METADATA), falling back to the legacy
 * environment variable for direct invocations. The metadata moved
 * to a file because a single environment string is capped (128 KiB
 * on Linux) and a large enough project crossed it.
 */
func buildMetadataValue(key, legacyEnv string) string {
	if path := os.Getenv("GECKO_BUILD_METADATA"); path != "" {
		if data, err := os.ReadFile(path); err == nil {
			var values map[string]string
			if json.Unmarshal(data, &values) == nil {
				if value, ok := values[key]; ok {
					return value
				}
			}
		}
	}
	return os.Getenv(legacyEnv)
}

func aliasMap() map[string]string {
	aliasOnce.Do(func() {
		raw := buildMetadataValue("importAliases", "GECKO_IMPORT_ALIASES")
		if raw == "" {
			return
		}
		var aliases map[string]string
		if err := json.Unmarshal([]byte(raw), &aliases); err == nil {
			resolvedAliases = aliases
		}
	})
	return resolvedAliases
}

// Resolve maps a Gecko import path through the manifest alias map.
func Resolve(filename, lit string) string {
	if !strings.HasSuffix(filename, ".gk") {
		return lit
	}
	/**
	 * Manifest aliases belong to the user project. Standard library
	 * sources (migrated .gk packages inside the toolchain root) must
	 * resolve imports as written, or a project alias named e.g.
	 * "strings" would rewrite bufio's own strings import into a cycle.
	 */
	if goroot := os.Getenv("GOROOT"); goroot != "" &&
		strings.HasPrefix(filename, filepath.Join(goroot, "src")+string(filepath.Separator)) {
		return lit
	}
	if strings.Contains(filename, filepath.Join("libexec", "gecko", "src")+string(filepath.Separator)) ||
		strings.Contains(filename, filepath.Join("libexec", "gecko", "goroot", "src")+string(filepath.Separator)) {
		return lit
	}
	raw, quoted := lit, false
	if unquoted, err := strconv.Unquote(lit); err == nil {
		raw, quoted = unquoted, true
	}
	resolved := raw
	key, suffix := raw, ""
	if slash := strings.IndexByte(raw, '/'); slash >= 0 {
		key, suffix = raw[:slash], raw[slash+1:]
	}
	if mapped, ok := aliasMap()[key]; ok {
		resolved = mapped
		if suffix != "" {
			resolved = strings.TrimSuffix(mapped, "/") + "/" + suffix
		}
	} else if os.Getenv("GECKO_SHORT_LOCAL") == "1" {
		modulePath := os.Getenv("GECKO_MODULE_PATH")
		base := os.Getenv("GECKO_IMPORT_BASE")
		if modulePath != "" && base != "" && raw != modulePath && !strings.HasPrefix(raw, modulePath+"/") {
			if info, err := os.Stat(filepath.Join(base, filepath.FromSlash(raw))); err == nil && info.IsDir() {
				resolved = modulePath + "/" + raw
			}
		}
	}
	if resolved == raw {
		return lit
	}
	if quoted {
		return strconv.Quote(resolved)
	}
	return resolved
}
