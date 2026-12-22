package services

import "encoding/json"

// walkLockups calls visit with each lockupViewModel in YouTube's data, in the
// order the page lists them, until visit returns false. It reports whether it
// ran to the end.
func walkLockups(node any, visit func(lockup any) bool) bool {
	switch n := node.(type) {
	case []any:
		for _, v := range n {
			if !walkLockups(v, visit) {
				return false
			}
		}
	case map[string]any:
		if l, ok := n["lockupViewModel"]; ok {
			return visit(l)
		}
		for _, v := range n {
			if !walkLockups(v, visit) {
				return false
			}
		}
	}
	return true
}

// decodeLockup reads a lockupViewModel into into, which describes the parts of
// it that matter. It reports whether that worked.
func decodeLockup(lockup any, into any) bool {
	b, err := json.Marshal(lockup)
	return err == nil && json.Unmarshal(b, into) == nil
}
