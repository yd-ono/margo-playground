package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/x509"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/margo-demo/margo/internal/gateway"
	"github.com/margo-demo/margo/pkg/factory"
	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/oci"
	"github.com/margo-demo/margo/pkg/spiffe"
)

func usage() {
	fmt.Fprintln(os.Stderr, `margo-gateway — Margo WFM gateway (north: Margo, south: flightctl)

  serve                                   run the gateway
  init-pki -dir D -td TD -host H...       create trust-domain CA + infrastructure TLS certs
  publish  -registry R -repo NAME -dir D  push an Application Package (margo.yaml + resources)
  push-compose -registry R -repo NAME -version V -dir D
                                          push a Margo Compose Archive component
  factory init -dir D -name N             device manufacturer: create the manufacturer CA (zero-touch)
  factory idevid -dir D -serial S -model M -out O
                                          device manufacturer: issue an IDevID (O/device.crt, O/device.key)`)
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "serve":
		g, err := gateway.New(gateway.ConfigFromEnv())
		if err != nil {
			log.Fatal(err)
		}
		log.Fatal(g.Run())
	case "init-pki":
		fset := flag.NewFlagSet("init-pki", flag.ExitOnError)
		dir := fset.String("dir", "/data/pki", "pki directory")
		td := fset.String("td", "margo.demo", "trust domain")
		hosts := fset.String("hosts", "localhost,127.0.0.1", "comma separated SANs for infrastructure TLS")
		_ = fset.Parse(os.Args[2:])
		if err := gateway.InitPKI(*dir, *td, strings.Split(*hosts, ",")); err != nil {
			log.Fatal(err)
		}
		fmt.Println("pki ready in", *dir)
	case "publish":
		fset := flag.NewFlagSet("publish", flag.ExitOnError)
		reg := fset.String("registry", "margo-registry:5000", "registry host:port")
		repo := fset.String("repo", "", "repository name")
		dir := fset.String("dir", "", "package directory (margo.yaml + resources/)")
		ca := fset.String("ca", "/data/pki/margo-infra-ca.crt", "registry CA")
		_ = fset.Parse(os.Args[2:])
		c := client(*reg, *ca)
		desc, err := os.ReadFile(filepath.Join(*dir, "margo.yaml"))
		if err != nil {
			log.Fatal(err)
		}
		res := map[string]gateway.PackageFile{}
		_ = filepath.WalkDir(*dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				rel, _ := filepath.Rel(*dir, p)
				b, _ := os.ReadFile(p)
				res[rel] = gateway.PackageFile{Data: b}
			}
			return nil
		})
		tag, dg, err := gateway.PublishPackage(c, *repo, desc, res)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("pushed %s:%s (%s)\n", *repo, tag, dg)
	case "push-compose":
		fset := flag.NewFlagSet("push-compose", flag.ExitOnError)
		reg := fset.String("registry", "margo-registry:5000", "registry host:port")
		repo := fset.String("repo", "", "repository name")
		ver := fset.String("version", "", "component version (SemVer, MUST equal the OCI tag)")
		dir := fset.String("dir", "", "directory containing compose.yaml (becomes the single top-level directory)")
		name := fset.String("name", "", "component name (top-level directory)")
		desc := fset.String("description", "", "description annotation")
		ca := fset.String("ca", "/data/pki/margo-infra-ca.crt", "registry CA")
		_ = fset.Parse(os.Args[2:])
		if *name == "" {
			*name = filepath.Base(*dir)
		}
		archive, err := composeArchive(*dir, *name)
		if err != nil {
			log.Fatal(err)
		}
		if _, err := gateway.ValidateComposeArchive(archive); err != nil {
			log.Fatal("archive invalid: ", err)
		}
		c := client(*reg, *ca)
		if _, err := c.PushBlob(*repo, []byte("{}")); err != nil {
			log.Fatal(err)
		}
		d, err := c.PushBlob(*repo, archive)
		if err != nil {
			log.Fatal(err)
		}
		m := &oci.Manifest{SchemaVersion: 2, MediaType: oci.MediaManifest, ArtifactType: margo.ArtifactTypeCompose, Config: oci.EmptyConfig(),
			Layers: []oci.Descriptor{{MediaType: margo.MediaComposeArchive, Digest: d.Digest, Size: d.Size, Annotations: map[string]string{
				"org.margo.component.type": "compose", "org.margo.component.version": *ver,
				"org.opencontainers.image.title": *name, "org.opencontainers.image.version": *ver,
				"org.opencontainers.image.authors": "Margo demo (demo@margo.demo)", "org.opencontainers.image.description": *desc}}}}
		md, err := c.PushManifest(*repo, *ver, m)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("pushed compose component %s:%s (%s)\n", *repo, *ver, md)
	case "factory":
		if len(os.Args) < 3 {
			usage()
		}
		fset := flag.NewFlagSet("factory", flag.ExitOnError)
		dir := fset.String("dir", "/factory", "manufacturer CA directory")
		name := fset.String("name", "Northstar Industrial Devices", "manufacturer name")
		serial := fset.String("serial", "", "device serial number")
		model := fset.String("model", "Edge Controller", "device model")
		out := fset.String("out", "", "output directory for device.crt/device.key")
		_ = fset.Parse(os.Args[3:])
		ca, err := factory.Init(*dir, *name)
		if err != nil {
			log.Fatal(err)
		}
		switch os.Args[2] {
		case "init":
			fmt.Printf("manufacturer CA: %s (%s)\n", ca.Cert.Subject.CommonName, filepath.Join(*dir, "ca.crt"))
		case "idevid":
			if *serial == "" || *out == "" {
				log.Fatal("-serial and -out are required")
			}
			c, k, err := ca.IDevID(*serial, *model)
			if err != nil {
				log.Fatal(err)
			}
			_ = os.MkdirAll(*out, 0o700)
			if err := os.WriteFile(filepath.Join(*out, "device.crt"), c, 0o644); err != nil {
				log.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(*out, "device.key"), k, 0o600); err != nil {
				log.Fatal(err)
			}
			fmt.Printf("IDevID for serial %s written to %s\n", *serial, *out)
		default:
			usage()
		}
	default:
		usage()
	}
}

func client(reg, ca string) *oci.Client {
	pool := x509.NewCertPool()
	if b, err := os.ReadFile(ca); err == nil {
		if cs, err := spiffe.ParseCertsPEM(b); err == nil {
			for _, c := range cs {
				pool.AddCert(c)
			}
		}
	}
	return oci.NewClient(reg, pool)
}

// composeArchive builds a Margo Compose Archive: exactly one top-level
// directory containing compose.yaml and referenced files.
func composeArchive(dir, top string) ([]byte, error) {
	var files []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	sort.Strings(files)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: top + "/", Typeflag: tar.TypeDir, Mode: 0o755, ModTime: time.Unix(0, 0)})
	for _, f := range files {
		rel, _ := filepath.Rel(dir, f)
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		if err := tw.WriteHeader(&tar.Header{Name: top + "/" + filepath.ToSlash(rel), Mode: 0o644, Size: int64(len(b)), ModTime: time.Unix(0, 0), Typeflag: tar.TypeReg}); err != nil {
			return nil, err
		}
		_, _ = tw.Write(b)
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes(), nil
}
