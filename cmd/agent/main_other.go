//go:build !linux

package main

import "log"

func main() { log.Fatal("satronix-agent requires Linux") }
