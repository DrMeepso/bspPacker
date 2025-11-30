package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/andygrunwald/vdf"
)

type BSP_lump struct {
	Offset  int32
	Length  int32
	Version int32
	FourCC  int32 // non zero for compressed lumps
}

func main() {
	// we need to get the location of the file that was dragged in

	var filePath string
	if len(os.Args) < 2 {
		fmt.Println("Please drag and drop a BSP file onto the executable.")
		return
	} else {
		filePath = os.Args[1]
	}

	// get a byte array of the file
	fileData, err := os.ReadFile(filePath)
	if err != nil {
		fmt.Println("Error reading file:", err)
		return
	}

	// read the 4byte header
	header := string(fileData[0:4])
	if header != "VBSP" {
		fmt.Println("Not a valid BSP file.")
		return
	}

	// read the bsp version, int32
	bspVersion := binary.LittleEndian.Uint32(fileData[4:8])
	fmt.Printf("BSP Version: %d\n", bspVersion)

	var lumps [64]BSP_lump = [64]BSP_lump{}
	// read the 64 lumps
	for i := 0; i < 64; i++ {

		lumpOffset := 8 + (i * 16)
		lumpData := fileData[lumpOffset : lumpOffset+16]
		var lump BSP_lump
		lump.Offset = int32(binary.LittleEndian.Uint32(lumpData[0:4]))
		lump.Length = int32(binary.LittleEndian.Uint32(lumpData[4:8]))
		lump.Version = int32(binary.LittleEndian.Uint32(lumpData[8:12]))
		lump.FourCC = int32(binary.LittleEndian.Uint32(lumpData[12:16]))

		lumps[i] = lump
	}

	var TexDataStringDataLump = lumps[44]  // Array of char pointers to texture names
	var TexDataStringTableLump = lumps[43] // Actual texture name data, null terminated strings

	var TextureCount = TexDataStringDataLump.Length / 4
	fmt.Printf("Texture Count: %d\n", TextureCount)

	var materialNames []string = []string{}
	// read the texture names
	for i := 0; i < int(TextureCount); i++ {
		// read the char pointer
		pointerOffset := TexDataStringDataLump.Offset + int32(i*4)
		pointerData := fileData[pointerOffset : pointerOffset+4]
		stringPointer := TexDataStringTableLump.Offset + int32(binary.LittleEndian.Uint32(pointerData[0:4]))

		// read the string until null terminator
		var textureNameBytes []byte = []byte{}
		for j := stringPointer; j < int32(len(fileData)); j++ {
			b := fileData[j]
			if b == 0 {
				break
			}
			textureNameBytes = append(textureNameBytes, b)
		}
		textureName := string(textureNameBytes)
		materialNames = append(materialNames, textureName)
	}

	fmt.Printf("Found %d textures.\n", len(materialNames))
	println("Extracting pak file...")

	// if the /extracted folder exists, delete it
	if _, err := os.Stat("extracted"); err == nil {
		println("Deleting existing extracted folder...")
		err = os.RemoveAll("extracted")
		if err != nil {
			fmt.Println("Error deleting existing extracted folder:", err)
			return
		}
	}

	// save lump 40 (pak file) as a zip file to disk
	var PakLump = lumps[40]
	pakData := fileData[PakLump.Offset : PakLump.Offset+PakLump.Length]
	// use the zip reader to unextract the pak file to a ./extracted/ folder

	zipReader, err := zip.NewReader(strings.NewReader(string(pakData)), int64(len(pakData)))
	if err != nil {
		fmt.Println("Error reading pak file:", err)
		return
	}

	// create the extracted folder if it doesn't exist
	err = os.MkdirAll("extracted", os.ModePerm)
	if err != nil {
		fmt.Println("Error creating extracted folder:", err)
		return
	}

	// extract the files
	for _, file := range zipReader.File {
		extractedFilePath := "extracted/" + strings.ToLower(file.Name)

		// create the necessary directories
		err = os.MkdirAll(strings.TrimSuffix(extractedFilePath, "/"+file.Name), os.ModePerm)
		if err != nil {
			fmt.Println("Error creating directory:", err)
			return
		}

		// we have to make the folder structure for the file
		destPathDir := strings.Split(extractedFilePath, "/")
		if len(destPathDir) > 1 {
			err = os.MkdirAll(strings.Join(destPathDir[:len(destPathDir)-1], "/"), os.ModePerm)
			if err != nil {
				fmt.Println("Error creating directory structure:", err)
				return
			}
		}
		// create the file

		destFile, err := os.Create(extractedFilePath)
		if err != nil {
			fmt.Println("Error creating file:", err)
			return
		}
		defer destFile.Close()

		srcFile, err := file.Open()
		if err != nil {
			fmt.Println("Error opening file in pak:", err)
			return
		}
		defer srcFile.Close()

		_, err = io.Copy(destFile, srcFile)
		if err != nil {
			fmt.Println("Error copying file:", err)
			return
		}
	}

	fmt.Println("Extraction complete.")

	// all file that will have to be pulled from the game's vpk files
	var missingFiles []string = []string{}

	// loop though each material and check if there is a .vmt file for it
	for _, materialName := range materialNames {
		materialPath := "extracted/materials/" + strings.ToLower(materialName) + ".vmt"
		if _, err := os.Stat(materialPath); os.IsNotExist(err) {
			missingFiles = append(missingFiles, materialName+".vmt")
			//println("Missing material:", materialName+".vmt")
		}
	}

	// read all *_dir.vpk files in ../ folder (relative to the file)
	var vpkFiles []string = []string{}
	pathParts := strings.Split(filePath, "\\")
	gameFolder := strings.Join(pathParts[:len(pathParts)-2], "\\")
	dirEntries, err := os.ReadDir(gameFolder)
	if err != nil {
		fmt.Println("Error reading game folder:", err)
		return
	}
	for _, entry := range dirEntries {
		if strings.HasSuffix(entry.Name(), "_dir.vpk") {
			vpkFiles = append(vpkFiles, gameFolder+"\\"+entry.Name())
			println("Found VPK file:", entry.Name())
		}
	}

	allGameFiles := vpkDir{
		name:    "",
		entries: []fs.DirEntry{},
	}

	// read all the vpk files
	for _, vpkPath := range vpkFiles {
		// read the vpk file
		vpkArchive := readVPK(vpkPath)
		allGameFiles = MergeVPKDirs(allGameFiles, vpkArchive)
	}

	/*
		println("Contents of Game:")
		// list all folders in the / folder of the vpk
		for _, file := range findDirEntry(&allGameFiles, "materials").(*vpkDir).entries {
			println("	" + file.Name())
		}
	*/

	println("Attempting to recover", len(missingFiles), "missing materials from VPKs...")

	// check for each missing material if it exists in the vpk files
	for _, missingFile := range missingFiles {
		//println("Searching for missing material in VPKs:", missingFile)
		pathParts := strings.Split(strings.ToLower(missingFile), "/")
		var currentDir *vpkDir = findDirEntry(&allGameFiles, "materials").(*vpkDir)
		found := true
		for i, part := range pathParts {
			if i == len(pathParts)-1 {
				// last part, the file
				entry := findDirEntry(currentDir, part)
				if entry == nil {
					found = false
					break
				} else {
					//println("Recovered missing material in VPKs:", missingFile)

					// extract the file to the extracted/materials/ folder
					vpkFile := entry.(*vpkFile)
					destPath := "extracted/materials/" + strings.ToLower(missingFile)
					// create the necessary directories

					var parts = strings.Split(destPath, "/")
					var folder = strings.Join(parts[:len(parts)-1], "/")

					err = os.MkdirAll(folder, os.ModePerm)
					if err != nil {
						fmt.Println("Error creating directory:", err)
						return
					}
					destFile, err := os.Create(destPath)
					if err != nil {
						fmt.Println("Error creating file:", err)
						return
					}
					defer destFile.Close()

					// read the file data from the vpk
					fileData := make([]byte, vpkFile.size)
					_, err = vpkFile.Read(fileData)
					if err != nil {
						fmt.Println("Error reading file from VPK:", err)
						return
					}

					_, err = destFile.Write(fileData)
					if err != nil {
						fmt.Println("Error writing file to disk:", err)
						return
					}
				}
			} else {
				// directory
				entry := findDirEntry(currentDir, part)
				if entry == nil {
					found = false
					println("Could not find missing material in VPKs:", missingFile)
					break
				} else {
					currentDir = entry.(*vpkDir)
				}
			}
			if !found {
				println("Could not find missing material in VPKs:", missingFile)
			}
		}
	}

	fmt.Println("Material recovery complete.")

	var fetchMissingFiles func() int
	fetchMissingFiles = func() int {

		var newMaterials = 0

		// track textures we've already tried to fetch and failed
		var cantFindTextures = make([]string, 0)

		// get a list of all the .vmt files in the extracted/ folder
		var mtlFiles []string = []string{}
		err = filepath.Walk("extracted/materials/", func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if !info.IsDir() && strings.HasSuffix(info.Name(), ".vmt") {
				mtlFiles = append(mtlFiles, path)
			}
			return nil
		})

		for _, mtlFilePath := range mtlFiles {

			// open the file
			materialFile, err := os.Open(mtlFilePath)
			if err != nil {
				fmt.Println("Error opening material file:", err)
				continue
			}
			defer materialFile.Close()

			// read the file and remove any lines starting with //, it confuses the vdf parser
			var cleanedLines []string = []string{}
			materialData, err := io.ReadAll(materialFile)
			if err != nil {
				fmt.Println("Error reading material file:", err)
				continue
			}
			lines := strings.Split(string(materialData), "\n")
			for _, line := range lines {
				trimmedLine := strings.TrimSpace(line)
				if strings.HasPrefix(trimmedLine, "//") {
					continue
				}
				line = strings.ReplaceAll(line, "\\", "/")
				cleanedLines = append(cleanedLines, line)
			}
			cleanedData := strings.Join(cleanedLines, "\n")

			// create a new reader from the cleaned data
			cleanedReader := strings.NewReader(cleanedData)

			p := vdf.NewParser(cleanedReader)
			mtlData, err := p.Parse()
			if err != nil {
				fmt.Println("Error parsing VMT file:", err)
				continue
			}

			// print the material name and shader, shader names start with a capitol letter

			var texturePathPropertys = []string{
				// Inherited/Common (UnlitGeneric, LightmappedGeneric, VertexLitGeneric)
				"$basetexture", // Main diffuse texture
				"$albedo",      // Albedo texture (alternative to basetexture)

				// UnlitGeneric, LightmappedGeneric, VertexLitGeneric
				"$detail", // Detail texture for close-up detail

				// UnlitGeneric, LightmappedGeneric, VertexLitGeneric
				"$envmap",     // Environment/reflection cubemap
				"$envmapmask", // Mask controlling where envmap appears

				// UnlitGeneric, VertexLitGeneric
				"$selfillummask", // Self-illumination mask texture

				// LightmappedGeneric only
				"$basetexture2",         // Second texture for blending (displacements)
				"$blendmodulatetexture", // Texture for blend modulation

				// LightmappedGeneric, VertexLitGeneric
				"$bumpmap", // Normal map

				// LightmappedGeneric only
				"$bumpmap2",         // Second normal map (for blending)
				"$bumpmask",         // Bump mask texture
				"$lightwarptexture", // 1D ramp for light tinting

				// VertexLitGeneric only
				"$compress",                  // Compression wrinklemap
				"$stretch",                   // Expansion wrinklemap
				"$bumpcompress",              // Compression normal map
				"$bumpstretch",               // Expansion normal map
				"$phongexponenttexture",      // Phong exponent map
				"$phongwarptexture",          // Specular warp texture
				"$sheenmap",                  // Weapon sheen texture
				"$sheenmapmask",              // Weapon sheen mask
				"$emissiveblendbasetexture",  // Emissive base texture
				"$emissiveblendtexture",      // Emissive texture
				"$emissiveblendflowtexture",  // Emissive flow map
				"$fleshinteriortexture",      // Flesh color texture
				"$fleshinteriornoisetexture", // Flesh noise texture
				"$fleshbordertexture1d",      // Flesh border 1D texture
				"$fleshnormaltexture",        // Flesh normal texture
				"$fleshsubsurfacetexture",    // Flesh subsurface texture
				"$fleshcubetexture",          // Flesh cubemap
			}

			// get all keys in the root of the vdf
			var readShader func(m map[string]interface{})
			readShader = func(m map[string]interface{}) {

				for key, value := range m {
					// check if the key starts with a capital letter
					if len(key) > 0 && key[0] >= 'A' && key[0] <= 'Z' {
						readShader(value.(map[string]interface{}))
					}
					// check if the key starts with a $
					if len(key) > 0 && key[0] == '$' {
						for _, texturePathProperty := range texturePathPropertys {
							if key == texturePathProperty {
								texturePath := strings.ReplaceAll(value.(string), "\\", "/")
								//println(value.(string))
								//println("Material:", materialName, "has texture property", key, "with path:", texturePath)

								// check if the texture exists in the extracted folder
								textureFullFSPath := "extracted/materials/" + strings.ToLower(texturePath) + ".vtf"
								if slices.Contains(cantFindTextures, strings.ToLower(texturePath)) {
									continue
								}
								if _, err := os.Stat(textureFullFSPath); os.IsNotExist(err) {
									// texture is missing, try to get it from the vpk files
									newMaterials++

									var textureFullVPKPath = "materials/" + strings.ToLower(texturePath) + ".vtf"

									var parts = strings.Split(textureFullVPKPath, "/")
									var newTex = getFileFromVPK(&allGameFiles, parts)

									if newTex != nil {
										//println("Recovering texture file:", textureFullVPKPath)

										// create the necessary directories
										var folder = strings.Join(parts[:len(parts)-1], "/")

										err = os.MkdirAll("extracted/"+folder, os.ModePerm)
										if err != nil {
											fmt.Println("Error creating directory:", err)
											return
										}
										destFile, err := os.Create("./extracted/materials/" + strings.ToLower(texturePath) + ".vtf")
										if err != nil {
											fmt.Println("Error creating file:", err)
											return
										}
										defer destFile.Close()

										// read the file data from the vpk
										fileData := make([]byte, newTex.size)
										_, err = newTex.Read(fileData)
										if err != nil {
											fmt.Println("Error reading file from VPK:", err)
											return
										}

										_, err = destFile.Write(fileData)
										if err != nil {
											fmt.Println("Error writing file to disk:", err)
											return
										}
									} else {
										cantFindTextures = append(cantFindTextures, strings.ToLower(texturePath))
										println("Could not find texture in VPKs:", textureFullVPKPath)
										newMaterials-- // don't count this as a new material since we couldn't find it
									}
								}
							}
						}
					}
					if key == "patch" {

						// we need to extract the included file
						// its at the "include" key

						if _, ok := value.(map[string]interface{})["include"]; !ok {
							continue
						}
						var includedFile = value.(map[string]interface{})["include"].(string)
						includedFilePath := "extracted/" + strings.ToLower(includedFile)
						// check if the file exists
						if _, err := os.Stat(includedFilePath); os.IsNotExist(err) {
							newMaterials++

							// grab the file from the vpk files
							var parts = strings.Split(strings.ToLower(includedFile), "/")
							var newMtl = getFileFromVPK(&allGameFiles, parts)

							if newMtl != nil {
								// create the necessary directories
								var folder = strings.Join(parts[:len(parts)-1], "/")

								err = os.MkdirAll("extracted/"+folder, os.ModePerm)
								if err != nil {
									fmt.Println("Error creating directory:", err)
									return
								}
								destFile, err := os.Create("extracted/" + strings.ToLower(includedFile))
								if err != nil {
									fmt.Println("Error creating file:", err)
									return
								}
								defer destFile.Close()

								// read the file data from the vpk
								fileData := make([]byte, newMtl.size)
								_, err = newMtl.Read(fileData)
								if err != nil {
									fmt.Println("Error reading file from VPK:", err)
									return
								}

								_, err = destFile.Write(fileData)
								if err != nil {
									fmt.Println("Error writing file to disk:", err)
									return
								}
							}
						}
					}
				}
			}

			readShader(mtlData)
		}

		return newMaterials
	}

	var hasUnreadMaterialFiles = true
	for hasUnreadMaterialFiles {
		println("Checking for missing material files...")
		missingCount := fetchMissingFiles()
		if missingCount == 0 {
			hasUnreadMaterialFiles = false
		} else {
			println("Recovered", missingCount, "additional files. Rechecking for more...")
		}
	}
	println("All map texture dependencies should be recovered now.")

	var zipData []byte
	zipData, err = createZipFromExtracted("extracted")
	if err != nil {
		fmt.Println("Error creating zip from extracted folder:", err)
		return
	}

	// check if any of the other lumps start after the end of the pak lump
	var pakEnd = PakLump.Offset + PakLump.Length
	for i, lump := range lumps {
		if lump.Offset > pakEnd {
			fmt.Printf("Warning: Lump %d starts after the end of the pak lump. Offset: %d, Pak End: %d\n", i, lump.Offset, pakEnd)
		}
	}

	// grab the bsp data and replace the pak lump with the new one
	// then replace the old pak lump with the zip data

	// get the offset of the pak lump length in the bsp file
	// header is 8 bytes, each lump is 16 bytes, pak lump is lump 40
	pakLumpLengthOffset := 8 + (40 * 16) + 4 // length is at offset +4 in the lump
	binary.LittleEndian.PutUint32(fileData[pakLumpLengthOffset:pakLumpLengthOffset+4], uint32(len(zipData)))

	// now we need to replace the pak lump data
	var newBSPData bytes.Buffer
	newBSPData.Write(fileData[:PakLump.Offset])
	newBSPData.Write(zipData)
	newBSPData.Write(fileData[PakLump.Offset+PakLump.Length:])

	// write the new bsp data to disk
	err = os.WriteFile("repacked_map.bsp", newBSPData.Bytes(), 0644)
	if err != nil {
		fmt.Println("Error writing repacked BSP file:", err)
		return
	}

	fmt.Println("Repacked BSP file created as repacked_map.bsp")

	// cleanup extracted folder
	err = os.RemoveAll("extracted")
	if err != nil {
		fmt.Println("Error deleting extracted folder:", err)
		return
	}

	fmt.Println("Temporary extracted folder deleted.")
	println("All done!")

}

func findDirEntry(dir *vpkDir, name string) fs.DirEntry {
	for _, entry := range dir.entries {
		if entry.Name() == name {
			return entry
		}
	}
	return nil
}

func getFileFromVPK(dir *vpkDir, pathParts []string) *vpkFile {

	var currentDir *vpkDir = dir

	for i, part := range pathParts {
		if i == len(pathParts)-1 {
			// last part, the file
			entry := findDirEntry(currentDir, part)
			if entry == nil {
				return nil
			} else {
				return entry.(*vpkFile)
			}
		} else {
			// directory
			entry := findDirEntry(currentDir, part)
			if entry == nil {
				return nil
			} else {
				currentDir = entry.(*vpkDir)
			}
		}
	}
	return nil
}

func createZipFromExtracted(extractedDir string) ([]byte, error) {
	// Create a bytes buffer to write the zip to
	var buf bytes.Buffer

	// Create a new zip writer
	zipWriter := zip.NewWriter(&buf)
	defer zipWriter.Close()

	// Walk through the extracted directory
	err := filepath.Walk(extractedDir, func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Skip the root directory itself
		if path == extractedDir {
			return nil
		}

		// Get the relative path for the zip entry
		relPath, err := filepath.Rel(extractedDir, path)
		if err != nil {
			return fmt.Errorf("failed to get relative path: %w", err)
		}

		// Convert Windows path separators to forward slashes for zip compatibility
		relPath = filepath.ToSlash(relPath)

		if info.IsDir() {
			// Add directory entry (with trailing slash)
			_, err := zipWriter.Create(relPath + "/")
			return err
		}

		// Create a header for the file with Store (no compression) method
		header := &zip.FileHeader{
			Name:   relPath,
			Method: zip.Store, // Use Store method for no compression
		}
		header.SetModTime(info.ModTime())

		// Create the file entry in the zip
		writer, err := zipWriter.CreateHeader(header)
		if err != nil {
			return fmt.Errorf("failed to create zip entry: %w", err)
		}

		// Open the source file
		file, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("failed to open file %s: %w", path, err)
		}
		defer file.Close()

		// Copy the file contents to the zip
		_, err = io.Copy(writer, file)
		if err != nil {
			return fmt.Errorf("failed to write file %s to zip: %w", path, err)
		}

		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to walk directory: %w", err)
	}

	// Close the zip writer to finalize the archive
	err = zipWriter.Close()
	if err != nil {
		return nil, fmt.Errorf("failed to close zip writer: %w", err)
	}

	fmt.Printf("Successfully created zip archive in memory (%d bytes)\n", buf.Len())
	return buf.Bytes(), nil
}
