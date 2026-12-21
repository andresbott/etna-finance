package backup

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// zipWriter wraps a zip.Writer and its underlying file.
type zipWriter struct {
	file   *os.File
	writer *zip.Writer
}

// Close finishes the zip and syncs it to disk. It closes the file also when the zip writer fails.
func (zw *zipWriter) Close() error {
	err := zw.writer.Close()
	if err == nil {
		err = zw.file.Sync()
	}
	return errors.Join(err, zw.file.Close())
}

// writeZipFile creates the zip file dest with the entries that fill writes. It writes to dest.tmp and
// renames that file at the end, so a file with the name dest is always complete. Any error, also one
// of closing the file, is returned and leaves neither of the two files behind.
func writeZipFile(dest string, fill func(*zipWriter) error) (err error) {
	tmp := dest + ".tmp"
	zw, err := createZipFile(tmp)
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		if !complete {
			err = errors.Join(err, os.Remove(tmp))
		}
	}()

	if err := errors.Join(fill(zw), zw.Close()); err != nil {
		return fmt.Errorf("failed to write zip file: %w", err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		return fmt.Errorf("failed to rename zip file: %w", err)
	}
	complete = true
	return nil
}

// createZipFile initializes the zipWriter. The file must not exist yet.
func createZipFile(dest string) (*zipWriter, error) {
	f, err := os.OpenFile(dest, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o666) //nolint: gosec // destination is sanitized before calling the private function, and the mode is the one of os.Create
	if err != nil {
		return nil, fmt.Errorf("failed to create zip file: %w", err)
	}

	zw := &zipWriter{
		file:   f,
		writer: zip.NewWriter(f),
	}
	return zw, nil
}

// writeJSONFile writes a JSON file into the provided zip.Writer.
func (zw *zipWriter) writeJSONFile(filename string, data any) error {
	jsonData, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}

	f, err := zw.writer.Create(filename)
	if err != nil {
		return fmt.Errorf("failed to create file in zip: %w", err)
	}

	if _, err := f.Write(jsonData); err != nil {
		return fmt.Errorf("failed to write JSON data: %w", err)
	}

	return nil
}

// writeBinaryFile writes raw bytes into the zip archive at the given path.
func (zw *zipWriter) writeBinaryFile(filename string, data []byte) error {
	f, err := zw.writer.Create(filename)
	if err != nil {
		return fmt.Errorf("failed to create file in zip: %w", err)
	}

	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("failed to write binary data: %w", err)
	}

	return nil
}
