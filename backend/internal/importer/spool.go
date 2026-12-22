package importer

import (
	"bufio"
	"encoding/gob"
	"fmt"
	"io"
	"os"
)

// rowSpool keeps the normalized rows of a source in a temporary file between
// reading them and writing them to the database. In memory, the rows of a
// large workbook would need several times what the rest of an import does.
type rowSpool struct {
	file  *os.File
	buf   *bufio.Writer
	enc   *gob.Encoder
	count int
}

// newRowSpool creates the file in dir. The caller deletes it with dir.
func newRowSpool(dir string) (*rowSpool, error) {
	f, err := os.CreateTemp(dir, "rows-*")
	if err != nil {
		return nil, fmt.Errorf("create row spool: %w", err)
	}
	buf := bufio.NewWriterSize(f, 1<<16)
	return &rowSpool{file: f, buf: buf, enc: gob.NewEncoder(buf)}, nil
}

func (s *rowSpool) add(row sourceRow) error {
	if err := s.enc.Encode(&row); err != nil {
		return fmt.Errorf("spool row: %w", err)
	}
	s.count++
	return nil
}

// each calls fn for every added row, in order, until fn fails. No row can be
// added after it.
func (s *rowSpool) each(fn func(sourceRow) error) error {
	if err := s.buf.Flush(); err != nil {
		return fmt.Errorf("spool rows: %w", err)
	}
	if _, err := s.file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("read spooled rows: %w", err)
	}
	dec := gob.NewDecoder(bufio.NewReaderSize(s.file, 1<<16))
	for range s.count {
		var row sourceRow
		if err := dec.Decode(&row); err != nil {
			return fmt.Errorf("read spooled row: %w", err)
		}
		if err := fn(row); err != nil {
			return err
		}
	}
	return nil
}

func (s *rowSpool) Close() error {
	return s.file.Close()
}
