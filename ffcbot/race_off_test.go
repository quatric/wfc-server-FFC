//go:build !race

package main

// raceBuild: the test binary was built with -race (heap measurements are inflated).
const raceBuild = false
