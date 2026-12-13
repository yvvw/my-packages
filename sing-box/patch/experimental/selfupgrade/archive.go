package selfupgrade

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

func extractBinary(archivePath, assetName string, dst io.Writer) error {
	switch {
	case strings.HasSuffix(assetName, ".tar.gz"), strings.HasSuffix(assetName, ".tgz"):
		return extractFromTarGz(archivePath, dst)
	case strings.HasSuffix(assetName, ".zip"):
		return extractFromZip(archivePath, dst)
	default:
		return fmt.Errorf("unsupported archive format: %s", assetName)
	}
}

func extractFromTarGz(archivePath string, dst io.Writer) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open archive failed: %w", err)
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("read gzip archive failed: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar archive failed: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg || !isSingBoxBinary(hdr.Name) {
			continue
		}
		if _, err := io.Copy(dst, tr); err != nil {
			return fmt.Errorf("extract binary failed: %w", err)
		}
		return nil
	}

	return errors.New("binary sing-box not found in downloaded archive")
}

func extractFromZip(archivePath string, dst io.Writer) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open zip failed: %w", err)
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !isSingBoxBinary(f.Name) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("open zip entry failed: %w", err)
		}
		_, copyErr := io.Copy(dst, rc)
		_ = rc.Close()
		if copyErr != nil {
			return fmt.Errorf("extract binary from zip failed: %w", copyErr)
		}
		return nil
	}

	return errors.New("binary sing-box not found in downloaded archive")
}

func isSingBoxBinary(entryName string) bool {
	base := path.Base(strings.ReplaceAll(entryName, "\\", "/"))
	return base == "sing-box" || base == "sing-box.exe"
}
