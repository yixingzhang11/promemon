package utils

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// This is what we receive from
type MetricPayload []byte

type StorageHandler struct {
	HasInbox bool
	RootPath string
}

func (sh *StorageHandler) ReadMetrics(ip string) (MetricPayload, error) {
	fp := sh.getFilePath(ip)
	file, err := os.ReadFile(fp)
	if err != nil {
		return nil, fmt.Errorf("Error reading file %s : %w\n", fp, err)
	}
	return file, nil
}

func (sh *StorageHandler) SaveMetrics(data MetricPayload, ip string) error {
	fp := sh.getFilePath(ip)
	outFile, err := os.Create(fp)
	if err != nil {
		return fmt.Errorf("Error creating file %s : %w\n", fp, err)
	}
	defer outFile.Close()
	if _, err = io.Copy(outFile, bytes.NewBuffer(data)); err != nil {
		return fmt.Errorf("Error on copy : %w\n", err)
	}
	return nil
}

func (sh *StorageHandler) getFilePath(ip string) (fp string) {
	if sh.HasInbox {
		fp = filepath.Join(".", sh.RootPath, ip, "metrics")
	} else {
		fp = filepath.Join(".", "metrics")
	}
	return
}
