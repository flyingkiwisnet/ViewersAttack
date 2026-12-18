//go:build !linux

package main

func cpuSeconds() float64 { return -1 }
