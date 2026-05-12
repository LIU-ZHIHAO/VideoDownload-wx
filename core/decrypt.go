package core

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"res-downloader/core/shared"
	"strings"
)

func (r *Resource) wxDecodeString(decodeKey string) (string, error) {
	if _, err := exec.LookPath("node"); err != nil {
		return "", fmt.Errorf("node.js is required for video decryption but not found in PATH; install it from https://nodejs.org")
	}
	script, err := r.findDecryptScript()
	if err != nil {
		return "", err
	}
	nodeScript := `
import { pathToFileURL } from 'node:url';
const decryptPath = process.argv[1];
const decodeKey = process.argv[2];
const mod = await import(pathToFileURL(decryptPath).href);
const arr = mod.getDecryptionArray(decodeKey);
process.stdout.write(Buffer.from(arr).toString('base64'));
`
	cmd := exec.Command("node", "--input-type=module", "-e", nodeScript, script, decodeKey)
	cmd.Dir = filepath.Dir(filepath.Dir(filepath.Dir(script)))
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func (r *Resource) findDecryptScript() (string, error) {
	candidates := []string{}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "frontend", "src", "assets", "js", "decrypt.js"),
			filepath.Join(wd, "vendor", "res-downloader", "frontend", "src", "assets", "js", "decrypt.js"),
		)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "frontend", "src", "assets", "js", "decrypt.js"),
			filepath.Join(exeDir, "..", "..", "frontend", "src", "assets", "js", "decrypt.js"),
			filepath.Join(exeDir, "..", "..", "..", "vendor", "res-downloader", "frontend", "src", "assets", "js", "decrypt.js"),
		)
	}
	for _, candidate := range candidates {
		abs, err := filepath.Abs(candidate)
		if err == nil && shared.FileExist(abs) {
			return abs, nil
		}
	}
	return "", errors.New("frontend/src/assets/js/decrypt.js not found")
}

func (r *Resource) wxFileDecode(mediaInfo shared.MediaInfo, fileName, decodeStr string) (string, error) {
	sourceFile, err := os.Open(fileName)
	if err != nil {
		return "", err
	}
	defer sourceFile.Close()
	mediaInfo.SavePath = strings.ReplaceAll(fileName, ".mp4", "_decrypt.mp4")

	destinationFile, err := os.Create(mediaInfo.SavePath)
	if err != nil {
		return "", err
	}
	defer destinationFile.Close()

	_, err = io.Copy(destinationFile, sourceFile)
	if err != nil {
		return "", err
	}
	err = r.decodeWxFile(mediaInfo.SavePath, decodeStr)
	if err != nil {
		return "", err
	}
	return mediaInfo.SavePath, nil
}

func (r *Resource) decodeWxFile(fileName, decodeStr string) error {
	decodedBytes, err := base64.StdEncoding.DecodeString(decodeStr)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(fileName, os.O_RDWR, 0644)
	if err != nil {
		return err
	}
	defer file.Close()

	byteCount := len(decodedBytes)
	fileBytes := make([]byte, byteCount)
	n, err := file.Read(fileBytes)
	if err != nil && err != io.EOF {
		return err
	}

	if n < byteCount {
		byteCount = n
	}

	xorResult := make([]byte, byteCount)
	for i := 0; i < byteCount; i++ {
		xorResult[i] = decodedBytes[i] ^ fileBytes[i]
	}
	_, err = file.Seek(0, 0)
	if err != nil {
		return err
	}

	_, err = file.Write(xorResult)
	if err != nil {
		return err
	}
	return nil
}
