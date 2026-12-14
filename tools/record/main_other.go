//go:build !windows

package main

func main() { panic("only on Windows, or Wine") }
