package marketplace

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
)

// digestSkip özetten çıkarılan öğelerdir (sürüm kontrolü ve işletim sistemi artıkları).
var digestSkip = map[string]bool{".git": true, ".DS_Store": true}

// Digest paket klasörünün içerik özetidir: sıralı göreli yollar ve içerikler üzerinde sha256 ("sha256:<hex>"). Yol ve boyut her dosyanın önüne yazılır, böylece
// dosya sınırları belirsiz olmaz. Sembolik bağ hatadır (özet yalnız düz dosyaları kapsar).
func Digest(dir string) (string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if digestSkip[entry.Name()] {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			rel, _ := filepath.Rel(dir, path)
			return fmt.Errorf("sembolik bağ kabul edilmez: %s", filepath.ToSlash(rel))
		case entry.IsDir():
			return nil
		case !entry.Type().IsRegular():
			rel, _ := filepath.Rel(dir, path)
			return fmt.Errorf("düz dosya değil: %s", filepath.ToSlash(rel))
		}
		rel, _ := filepath.Rel(dir, path)
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	hash := sha256.New()
	for _, rel := range files {
		info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(hash, "%s\n%s\n", rel, strconv.FormatInt(info.Size(), 10))
		file, err := os.Open(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		_, copyErr := io.Copy(hash, file)
		file.Close()
		if copyErr != nil {
			return "", copyErr
		}
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}
