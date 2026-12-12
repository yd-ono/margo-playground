// Package oci is a minimal OCI Distribution Specification v1.1 client used for
// the Margo Application Registry and the component (compose/helm) registry.
package oci

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	MediaManifest     = "application/vnd.oci.image.manifest.v1+json"
	MediaIndex        = "application/vnd.oci.image.index.v1+json"
	MediaEmptyConfig  = "application/vnd.oci.empty.v1+json"
	EmptyConfigDigest = "sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"
	AnnotationTitle   = "org.opencontainers.image.title"
)

type Descriptor struct {
	MediaType    string            `json:"mediaType"`
	Digest       string            `json:"digest"`
	Size         int64             `json:"size"`
	Data         string            `json:"data,omitempty"`
	ArtifactType string            `json:"artifactType,omitempty"`
	Annotations  map[string]string `json:"annotations,omitempty"`
}

type Manifest struct {
	SchemaVersion int               `json:"schemaVersion"`
	MediaType     string            `json:"mediaType"`
	ArtifactType  string            `json:"artifactType,omitempty"`
	Config        Descriptor        `json:"config"`
	Layers        []Descriptor      `json:"layers"`
	Annotations   map[string]string `json:"annotations,omitempty"`
}

type TagList struct {
	Name string   `json:"name"`
	Tags []string `json:"tags"`
}

// Client talks to one registry host.
type Client struct {
	Host   string // host[:port]
	Scheme string
	HTTP   *http.Client
	// Trace receives a one-line record of each request (for the UI interface log).
	Trace func(method, url string, status int, note string)
}

func NewClient(host string, roots *x509.CertPool) *Client {
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	return &Client{Host: host, Scheme: "https", HTTP: &http.Client{Transport: tr, Timeout: 60 * time.Second}}
}

func Digest(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}

// ParseRef splits "oci://host[:port]/repo/path" into host and repository.
func ParseRef(ref string) (host, repo string, err error) {
	r := strings.TrimPrefix(ref, "oci://")
	i := strings.IndexByte(r, '/')
	if i <= 0 {
		return "", "", fmt.Errorf("invalid OCI reference %q", ref)
	}
	return r[:i], r[i+1:], nil
}

func (c *Client) url(p string) string { return c.Scheme + "://" + c.Host + p }

func (c *Client) do(req *http.Request, note string) (*http.Response, error) {
	resp, err := c.HTTP.Do(req)
	if c.Trace != nil {
		st := 0
		if resp != nil {
			st = resp.StatusCode
		}
		c.Trace(req.Method, req.URL.String(), st, note)
	}
	return resp, err
}

// Tags lists tags (OCI "Listing Tags"), optionally with n/last pagination.
func (c *Client) Tags(repo string, n int, last string) (*TagList, error) {
	q := url.Values{}
	if n > 0 {
		q.Set("n", fmt.Sprint(n))
	}
	if last != "" {
		q.Set("last", last)
	}
	u := c.url("/v2/" + repo + "/tags/list")
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	resp, err := c.do(req, "list tags")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("tags list %s: HTTP %d", repo, resp.StatusCode)
	}
	var tl TagList
	return &tl, json.NewDecoder(resp.Body).Decode(&tl)
}

// Catalog lists repositories (registry extension /v2/_catalog).
func (c *Client) Catalog() ([]string, error) {
	req, _ := http.NewRequest(http.MethodGet, c.url("/v2/_catalog?n=1000"), nil)
	resp, err := c.do(req, "catalog")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("catalog: HTTP %d", resp.StatusCode)
	}
	var out struct {
		Repositories []string `json:"repositories"`
	}
	return out.Repositories, json.NewDecoder(resp.Body).Decode(&out)
}

// GetManifest pulls an image manifest by tag or digest and returns it with its
// raw bytes and content digest.
func (c *Client) GetManifest(repo, ref string) (*Manifest, []byte, string, error) {
	req, _ := http.NewRequest(http.MethodGet, c.url("/v2/"+repo+"/manifests/"+ref), nil)
	req.Header.Set("Accept", MediaManifest)
	resp, err := c.do(req, "pull manifest")
	if err != nil {
		return nil, nil, "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return nil, nil, "", fmt.Errorf("manifest %s:%s: HTTP %d", repo, ref, resp.StatusCode)
	}
	d := Digest(raw)
	if strings.HasPrefix(ref, "sha256:") && ref != d {
		return nil, nil, "", fmt.Errorf("manifest digest mismatch")
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, nil, "", err
	}
	return &m, raw, d, nil
}

// ResolveDigest returns the manifest digest of repo:tag (HEAD request).
func (c *Client) ResolveDigest(repo, tag string) (string, error) {
	req, _ := http.NewRequest(http.MethodHead, c.url("/v2/"+repo+"/manifests/"+tag), nil)
	req.Header.Set("Accept", MediaManifest+", application/vnd.docker.distribution.manifest.v2+json, "+MediaIndex+", application/vnd.docker.distribution.manifest.list.v2+json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("resolve %s:%s: HTTP %d", repo, tag, resp.StatusCode)
	}
	return resp.Header.Get("Docker-Content-Digest"), nil
}

// GetBlob pulls a blob and verifies its digest (OCI content addressing).
func (c *Client) GetBlob(repo, digest string) ([]byte, error) {
	req, _ := http.NewRequest(http.MethodGet, c.url("/v2/"+repo+"/blobs/"+digest), nil)
	resp, err := c.do(req, "pull blob")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("blob %s: HTTP %d", digest, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, err
	}
	if Digest(b) != digest {
		return nil, fmt.Errorf("blob digest verification failed for %s", digest)
	}
	return b, nil
}

// PushBlob uploads a blob (monolithic POST + PUT), skipping it if present.
func (c *Client) PushBlob(repo string, data []byte) (Descriptor, error) {
	d := Digest(data)
	head, _ := http.NewRequest(http.MethodHead, c.url("/v2/"+repo+"/blobs/"+d), nil)
	if resp, err := c.do(head, "check blob"); err == nil {
		resp.Body.Close()
		if resp.StatusCode == 200 {
			return Descriptor{Digest: d, Size: int64(len(data))}, nil
		}
	}
	req, _ := http.NewRequest(http.MethodPost, c.url("/v2/"+repo+"/blobs/uploads/"), nil)
	resp, err := c.do(req, "start upload")
	if err != nil {
		return Descriptor{}, err
	}
	resp.Body.Close()
	if resp.StatusCode != 202 {
		return Descriptor{}, fmt.Errorf("start upload: HTTP %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	lu, err := url.Parse(loc)
	if err != nil {
		return Descriptor{}, err
	}
	if !lu.IsAbs() {
		lu, _ = url.Parse(c.url(loc))
	}
	q := lu.Query()
	q.Set("digest", d)
	lu.RawQuery = q.Encode()
	put, _ := http.NewRequest(http.MethodPut, lu.String(), bytes.NewReader(data))
	put.Header.Set("Content-Type", "application/octet-stream")
	put.ContentLength = int64(len(data))
	resp, err = c.do(put, "upload blob")
	if err != nil {
		return Descriptor{}, err
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		return Descriptor{}, fmt.Errorf("upload blob: HTTP %d", resp.StatusCode)
	}
	return Descriptor{Digest: d, Size: int64(len(data))}, nil
}

// PushManifest uploads an image manifest under a tag.
func (c *Client) PushManifest(repo, tag string, m *Manifest) (string, error) {
	raw, _ := json.Marshal(m)
	req, _ := http.NewRequest(http.MethodPut, c.url("/v2/"+repo+"/manifests/"+tag), bytes.NewReader(raw))
	req.Header.Set("Content-Type", MediaManifest)
	resp, err := c.do(req, "push manifest")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 201 {
		b, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("push manifest: HTTP %d %s", resp.StatusCode, string(b))
	}
	return Digest(raw), nil
}

// EmptyConfig returns the OCI "empty config" descriptor.
func EmptyConfig() Descriptor {
	return Descriptor{MediaType: MediaEmptyConfig, Digest: EmptyConfigDigest, Size: 2, Data: "e30="}
}
