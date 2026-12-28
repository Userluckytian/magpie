package sidecarhost

import "strings"

// mergeEnv merges key=value overrides into a base environment, replacing
// existing keys (case-insensitively, safe on Windows).
func mergeEnv(base []string, extra map[string]string) []string {
	out := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		replace := false
		for ek := range extra {
			if strings.EqualFold(k, ek) {
				replace = true
				break
			}
		}
		if !replace {
			out = append(out, kv)
		}
	}
	for k, v := range extra {
		out = append(out, k+"="+v)
	}
	return out
}
