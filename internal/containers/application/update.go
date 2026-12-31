package application

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"golang.org/x/mod/semver"
)

// maxDownload bounds a file of a release, which is held in memory. The archive
// of the program has about 8 MB.
const maxDownload = 64 << 20

// Update says what an update did.
type Update struct {
	Version string `json:"version"` // of the running program
	Newest  string `json:"newest"`  // released version
	// File is the program that was replaced and Previous the file that keeps the
	// old version. Both are empty when the program was the newest already.
	File     string `json:"file,omitempty"`
	Previous string `json:"previous,omitempty"`
}

// UpdateAction replaces the program with its newest release.
type UpdateAction struct {
	releases Releases
	build    Build
}

// Run calls downloading before it fetches a newer version. The signature covers
// the archive, and the archive names its version, so neither the network nor
// GitHub can offer another program or an older one.
func (a UpdateAction) Run(ctx context.Context, downloading func(version string)) (*Update, error) {
	key, err := a.build.releaseKey()
	if err != nil {
		return nil, err
	}

	newest, err := a.releases.newest(ctx)
	if err != nil {
		return nil, err
	}

	update := &Update{Version: a.build.Version, Newest: newest}
	if semver.Compare(newest, a.build.Version) <= 0 {
		return update, nil
	}

	downloading(newest)

	folder := fmt.Sprintf("garminctl_%s_%s_%s", strings.TrimPrefix(newest, "v"), a.build.OS, a.build.Arch)
	url := a.releases.Files + "/" + newest + "/" + folder + ".tar.gz"

	archive, err := a.releases.get(ctx, url)
	if err != nil {
		return nil, err
	}

	signature, err := a.releases.get(ctx, url+".sig")
	if err != nil {
		return nil, err
	}

	digest := sha256.Sum256(archive)
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature); err != nil {
		return nil, fmt.Errorf("the signature of %s is wrong, nothing was changed: %w", newest, err)
	}

	program, err := unpack(archive, folder+"/garminctl")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", newest, err)
	}

	if update.File, err = a.build.File(); err != nil {
		return nil, err
	}

	update.Previous = update.File + ".previous"
	if err := replaceProgram(update.File, update.Previous, program); err != nil {
		return nil, err
	}

	return update, nil
}

// releaseKey refuses a program that no release can replace.
func (b Build) releaseKey() (*rsa.PublicKey, error) {
	if b.OS != "linux" {
		return nil, errors.New("self-update replaces the Linux program only; install the new version from " + page)
	}

	if b.Key == "" || !semver.IsValid(b.Version) {
		return nil, fmt.Errorf("this program (%s) is not from the archive of a release; update it the way it was installed, or see %s", b.Version, page)
	}

	der, err := base64.StdEncoding.DecodeString(b.Key)
	if err != nil {
		return nil, fmt.Errorf("the key of the releases: %w", err)
	}

	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, fmt.Errorf("the key of the releases: %w", err)
	}

	key, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("the key of the releases is not an RSA key")
	}

	return key, nil
}

// newest returns the version of the newest release that is no prerelease.
func (r Releases) newest(ctx context.Context) (string, error) {
	data, err := r.get(ctx, r.Newest)
	if err != nil {
		return "", err
	}

	var release struct {
		Version string `json:"tag_name"`
	}
	if err := json.Unmarshal(data, &release); err != nil {
		return "", fmt.Errorf("the newest release: %w", err)
	}

	if !semver.IsValid(release.Version) {
		return "", fmt.Errorf("the newest release has the version %q", release.Version)
	}

	return release.Version, nil
}

func (r Releases) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := r.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}

	if len(data) > maxDownload {
		return nil, fmt.Errorf("%s is larger than %d MB", url, maxDownload>>20)
	}

	return data, nil
}

// unpack returns one file of a .tar.gz archive.
func unpack(archive []byte, name string) ([]byte, error) {
	unzipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}

	files := tar.NewReader(unzipped)

	for {
		file, err := files.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("its archive has no %s", name)
		}

		if err != nil {
			return nil, err
		}

		if file.Name == name {
			return io.ReadAll(files)
		}
	}
}
