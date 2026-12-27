package main

// near reports whether two names are equal or differ by one insertion,
// deletion, replacement or swap of adjacent letters.
func near(a, b string) bool {
	if len(a) < len(b) {
		a, b = b, a
	}
	for len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	if len(a) == len(b)+1 {
		return a[1:] == b
	}
	if len(a) != len(b) {
		return false
	}
	return len(a) == 0 || a[1:] == b[1:] ||
		len(a) >= 2 && a[0] == b[1] && a[1] == b[0] && a[2:] == b[2:]
}
