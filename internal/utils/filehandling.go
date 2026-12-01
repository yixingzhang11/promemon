package utils

import (
	"log"
	"os"
)

func CreateDirectoryIfNotExists(path string) {
	//_ = os.MkdirAll(path, os.ModePerm)
	if err := os.MkdirAll(path, 0775); err != nil {
		log.Fatalf("failed to create directory %s: %v", path, err)
	}
}
