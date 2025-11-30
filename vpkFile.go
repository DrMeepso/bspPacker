package main

// implements fs.File for a file inside a VPK container
import (
	"io"
	"io/fs"
	"os"
	"time"
)

type vpkFile struct {
	containerFile string
	offset        uint64
	size          uint64
	name          string
}

func (f *vpkFile) Name() string {
	return f.name
}

func (f *vpkFile) Type() fs.FileMode {
	return 0444 // read-only file
}

func (f *vpkFile) IsDir() bool {
	return false
}

func (f *vpkFile) Read(b []byte) (int, error) {
	// read the container file and return the requested bytes
	file, err := os.Open(f.containerFile)
	if err != nil {
		return 0, err
	}
	defer file.Close()

	_, err = file.Seek(int64(f.offset), 0)
	if err != nil {
		return 0, err
	}

	return file.Read(b)
}

func (f *vpkFile) Close() error {
	// nothing to close since we open the file on each read
	return nil
}

func (f *vpkFile) Stat() (fs.FileInfo, error) {
	return &vpkFileInfo{
		name: f.name,
		size: int64(f.size),
	}, nil
}

func (f *vpkFile) Info() (fs.FileInfo, error) {
	return f.Stat()
}

// vpkDir represents a directory in the VPK archive
type vpkDir struct {
	name    string
	entries []fs.DirEntry
	offset  int // for ReadDir pagination
}

func (d *vpkDir) Name() string {
	return d.name
}

func (d *vpkDir) Type() fs.FileMode {
	return fs.ModeDir | 0555 // read-only directory
}

func (d *vpkDir) Read(b []byte) (int, error) {
	// directories cannot be read
	return 0, &fs.PathError{Op: "read", Path: d.name, Err: fs.ErrInvalid}
}

func (d *vpkDir) Close() error {
	return nil
}

func (d *vpkDir) Stat() (fs.FileInfo, error) {
	return &vpkDirInfo{name: d.name}, nil
}

func (d *vpkDir) Info() (fs.FileInfo, error) {
	return d.Stat()
}

func (f *vpkDir) IsDir() bool {
	return true
}

// ReadDir implements fs.ReadDirFile
func (d *vpkDir) ReadDir(n int) ([]fs.DirEntry, error) {
	if n <= 0 {
		// return all entries
		entries := d.entries[d.offset:]
		d.offset = len(d.entries)
		if len(entries) == 0 {
			return nil, io.EOF
		}
		return entries, nil
	}

	if d.offset >= len(d.entries) {
		return nil, io.EOF
	}

	end := d.offset + n
	if end > len(d.entries) {
		end = len(d.entries)
	}

	entries := d.entries[d.offset:end]
	d.offset = end

	if d.offset >= len(d.entries) {
		return entries, io.EOF
	}

	return entries, nil
}

type vpkFileInfo struct {
	name string
	size int64
}

func (fi *vpkFileInfo) Name() string       { return fi.name }
func (fi *vpkFileInfo) Size() int64        { return fi.size }
func (fi *vpkFileInfo) Mode() fs.FileMode  { return 0444 } // read-only file
func (fi *vpkFileInfo) ModTime() time.Time { return time.Time{} }
func (fi *vpkFileInfo) IsDir() bool        { return false }
func (fi *vpkFileInfo) Sys() interface{}   { return nil }

type vpkDirInfo struct {
	name string
}

func (di *vpkDirInfo) Name() string       { return di.name }
func (di *vpkDirInfo) Size() int64        { return 0 }
func (di *vpkDirInfo) Mode() fs.FileMode  { return fs.ModeDir | 0555 } // read-only directory
func (di *vpkDirInfo) ModTime() time.Time { return time.Time{} }
func (di *vpkDirInfo) IsDir() bool        { return true }
func (di *vpkDirInfo) Sys() interface{}   { return nil }

// vpkDirEntry implements fs.DirEntry
type vpkDirEntry struct {
	name  string
	isDir bool
	info  fs.FileInfo
}

func (e *vpkDirEntry) Name() string               { return e.name }
func (e *vpkDirEntry) IsDir() bool                { return e.isDir }
func (e *vpkDirEntry) Type() fs.FileMode          { return e.info.Mode().Type() }
func (e *vpkDirEntry) Info() (fs.FileInfo, error) { return e.info, nil }
