//go:build !windows

package main

// decodeGBK is a no-op off Windows (no GBK code page tables available).
func decodeGBK(b []byte) string { return string(b) }
