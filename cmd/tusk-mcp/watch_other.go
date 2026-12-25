//go:build !linux

package main

func newWatch() directoryWatch { return nil }
