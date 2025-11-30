package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// 32 bits is 4 bytes

type vpkHeaderV1 struct {
	Signature  uint32
	Version    uint32
	TreeLength uint32
}

// continues after vpkHeaderV1
type vpkHeaderV2 struct {
	FileDataSectionSize   uint32
	ArchiveMD5SectionSize uint32
	OtherMD5SectionSize   uint32
	SignatureSectionSize  uint32
}

type vpkDirectoryEntry struct {
	CRC32        uint32
	PreloadBytes uint16
	ArchiveIndex uint16
	EntryOffset  uint32
	EntryLength  uint32
	Terminator   uint16
}

func readVPK(vpkFilePath string) vpkDir {

	rootDir := vpkDir{
		name:    "/",
		entries: []fs.DirEntry{},
		offset:  0,
	}

	dirData, err := os.ReadFile(vpkFilePath)
	if err != nil {
		println("Error reading VPK file:", err.Error())
		panic(err)
	}

	offset := 0

	v1 := vpkHeaderV1{}
	binary.Read(bytes.NewReader(dirData[0:12]), binary.LittleEndian, &v1)

	offset += 12 // size of vpkHeaderV1

	if v1.Signature != 0x55AA1234 {
		println("Error reading VPK file:", err.Error())
		panic("invalid VPK signature")
	}
	if v1.Version == 2 {
		v2 := vpkHeaderV2{}
		binary.Read(bytes.NewReader(dirData[12:36]), binary.LittleEndian, &v2)
		_ = v2
		offset += 16 // size of vpkHeaderV2
	}

	for {
		// read extension
		extension, newOffset := readString(dirData, offset)
		offset = newOffset
		if extension == "" {
			break
		}

		extension = strings.ToLower(extension)

		//println("Reading extension:", extension)

		for {
			// read path
			path, newOffset := readString(dirData, offset)
			offset = newOffset
			if path == "" {
				break
			}

			path = strings.ToLower(path)

			//println(" Reading path:", path)

			// check if the path exists in rootDir, if not create it
			var currentDir *vpkDir = &rootDir
			var pathParts []string
			if path == " " {

			} else {
				pathParts = strings.Split(path, "/")

				for _, part := range pathParts {
					found := false
					for _, entry := range currentDir.entries {
						if dirEntry, ok := entry.(*vpkDir); ok {
							if dirEntry.name == part {
								currentDir = dirEntry
								found = true
								break
							}
						}
					}
					if !found {
						newDir := &vpkDir{
							name:    part,
							entries: []fs.DirEntry{},
						}
						currentDir.entries = append(currentDir.entries, newDir)
						currentDir = newDir
					}
				}
			}

			for {
				// read filename
				filename, newOffset := readString(dirData, offset)
				offset = newOffset
				if filename == "" {
					break
				}

				filename = strings.ToLower(filename)

				entry := vpkDirectoryEntry{}
				binary.Read(bytes.NewReader(dirData[offset:offset+18]), binary.LittleEndian, &entry)
				offset += 18

				continerPath := strings.Replace(vpkFilePath, "dir.vpk", fmt.Sprintf("%03d.vpk", entry.ArchiveIndex), 1)

				var fileOffset = entry.EntryOffset
				if entry.ArchiveIndex == 0x7fff {
					//println("File embedded in directory VPK:", filename+"."+extension)
					continerPath = vpkFilePath
					fileOffset = entry.EntryOffset + v1.TreeLength // offset in dir.vpk after the directory tree
				}

				newFile := &vpkFile{
					containerFile: continerPath,
					offset:        uint64(fileOffset),
					size:          uint64(entry.EntryLength),
					name:          filename + "." + extension,
				}

				currentDir.entries = append(currentDir.entries, newFile)
			}
		}
	}

	return rootDir
}

func readString(data []byte, offset int) (string, int) {
	str := ""
	for {
		char := data[offset]
		if char == 0 {
			break
		}
		str += string(char)
		offset++
	}
	return str, offset + 1
}

func MergeVPKDirs(dir1, dir2 vpkDir) vpkDir {
	mergedDir := vpkDir{
		name:    dir1.name,
		entries: []fs.DirEntry{},
		offset:  0,
	}

	entryMap := make(map[string]fs.DirEntry)

	// Add all entries from dir1
	for _, entry := range dir1.entries {
		entryMap[entry.Name()] = entry
	}

	// Add/merge entries from dir2
	for _, entry := range dir2.entries {
		existingEntry, exists := entryMap[entry.Name()]

		if !exists {
			// Entry doesn't exist in dir1, just add it
			entryMap[entry.Name()] = entry
		} else {
			// Entry exists in both - check if both are directories
			existingDir, existingIsDir := existingEntry.(*vpkDir)
			newDir, newIsDir := entry.(*vpkDir)

			if existingIsDir && newIsDir {
				// Both are directories - merge them recursively
				mergedSubDir := MergeVPKDirs(*existingDir, *newDir)
				entryMap[entry.Name()] = &mergedSubDir
			} else {
				// At least one is a file - dir2 overwrites dir1
				entryMap[entry.Name()] = entry
			}
		}
	}

	// Convert map back to slice
	for _, entry := range entryMap {
		mergedDir.entries = append(mergedDir.entries, entry)
	}

	return mergedDir
}
