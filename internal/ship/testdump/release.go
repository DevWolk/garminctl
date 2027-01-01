package testdump

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
)

// Release is a published version of garminctl. As the transport of a client it
// answers in the place of GitHub, and its key is in the place of the one that signs
// releases.
type Release struct {
	Key     string            // the public key, as a build gets it
	Offered map[string][]byte // by URL
	Asked   []string          // URLs, in their order; read them when nobody asks any more

	tb     testing.TB
	mu     sync.Mutex // Asked
	signer *rsa.PrivateKey
}

// The URLs of the release that NewRelease publishes.
const (
	ReleaseNewest  = "https://fixture.invalid/newest"
	ReleaseFiles   = "https://fixture.invalid/files"
	ReleaseFolder  = "garminctl_1.3.0_linux_amd64"
	ReleaseArchive = ReleaseFiles + "/v1.3.0/" + ReleaseFolder + ".tar.gz"
)

// NewRelease publishes v1.3.0 for Linux on amd64.
func NewRelease(tb testing.TB, program string) *Release {
	tb.Helper()

	signer, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		tb.Fatal(err)
	}

	key, err := x509.MarshalPKIXPublicKey(&signer.PublicKey)
	if err != nil {
		tb.Fatal(err)
	}

	r := &Release{tb: tb, signer: signer, Key: base64.StdEncoding.EncodeToString(key), Offered: map[string][]byte{
		ReleaseNewest: []byte(`{"tag_name":"v1.3.0","prerelease":false}`),
	}}
	r.Offer(r.Pack(ReleaseFolder, program))

	return r
}

// RoundTrip answers with what is offered under the URL.
func (r *Release) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.Asked = append(r.Asked, req.URL.String())
	r.mu.Unlock()

	status := http.StatusOK

	data, ok := r.Offered[req.URL.String()]
	if !ok {
		status = http.StatusNotFound
	}

	return &http.Response{
		StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(data)), Request: req,
	}, nil
}

// Offer publishes the archive with a signature that fits it.
func (r *Release) Offer(archive []byte) {
	r.tb.Helper()

	r.Offered[ReleaseArchive], r.Offered[ReleaseArchive+".sig"] = archive, r.Sign(archive)
}

// Sign returns the signature of data.
func (r *Release) Sign(data []byte) []byte {
	r.tb.Helper()

	digest := sha256.Sum256(data)

	signature, err := rsa.SignPKCS1v15(rand.Reader, r.signer, crypto.SHA256, digest[:])
	if err != nil {
		r.tb.Fatal(err)
	}

	return signature
}

// Pack returns an archive that has the program in a folder.
func (r *Release) Pack(folder, program string) []byte {
	r.tb.Helper()

	var data bytes.Buffer

	zipped := gzip.NewWriter(&data)
	files := tar.NewWriter(zipped)

	for _, file := range []struct{ name, content string }{{"README.md", "read me"}, {"garminctl", program}} {
		if err := files.WriteHeader(&tar.Header{Name: folder + "/" + file.name, Mode: 0o644, Size: int64(len(file.content))}); err != nil {
			r.tb.Fatal(err)
		}

		if _, err := files.Write([]byte(file.content)); err != nil {
			r.tb.Fatal(err)
		}
	}

	if err := errors.Join(files.Close(), zipped.Close()); err != nil {
		r.tb.Fatal(err)
	}

	return data.Bytes()
}
