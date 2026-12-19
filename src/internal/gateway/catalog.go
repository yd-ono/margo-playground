package gateway

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/oci"
)

// RegisterPackage registers an Application Package repository with the WFM and
// retrieves all its versions following the Application Registry retrieval
// workflow: tags list -> image manifest per version -> blobs.
func (g *Gateway) RegisterPackage(repo string) (*AppPackage, error) {
	repo = strings.Trim(strings.TrimSpace(repo), "/")
	if repo == "" {
		return nil, fmt.Errorf("repository name is required")
	}
	pkg := &AppPackage{Repository: repo, Registry: g.Cfg.RegistryHost, Versions: map[string]*AppVersion{}, RegisteredAt: time.Now()}
	known := map[string]string{} // version -> manifest digest retrieved earlier
	g.Store.RLock()
	if old, ok := g.Store.S.Packages[repo]; ok {
		pkg.RegisteredAt = old.RegisteredAt
		for tag, v := range old.Versions {
			known[tag] = v.ManifestDigest
		}
	}
	g.Store.RUnlock()

	// List Margo Application Package versions (paginated, n/last)
	var tags []string
	last := ""
	for {
		tl, err := g.Registry.Tags(repo, 50, last)
		if err != nil {
			return nil, err
		}
		tags = append(tags, tl.Tags...)
		if len(tl.Tags) < 50 {
			break
		}
		last = tl.Tags[len(tl.Tags)-1]
	}
	if len(tags) == 0 {
		return nil, fmt.Errorf("repository %q has no tags", repo)
	}
	for _, tag := range tags {
		v, err := g.fetchVersion(repo, tag)
		if err != nil {
			g.Events.Add(Event{Channel: "registry", Summary: fmt.Sprintf("%s:%s rejected: %v", repo, tag, err)})
			pkg.Error = fmt.Sprintf("%s: %v", tag, err)
			continue
		}
		if pkg.AppID != "" && pkg.AppID != v.Description.ID {
			pkg.Error = fmt.Sprintf("%s: application id %q differs from %q", tag, v.Description.ID, pkg.AppID)
			continue
		}
		pkg.AppID = v.Description.ID
		pkg.Versions[tag] = v
	}
	if len(pkg.Versions) == 0 {
		return nil, fmt.Errorf("no valid Margo application package version found: %s", pkg.Error)
	}
	pkg.Latest = latestVersion(pkg.Versions)
	g.Store.Lock()
	g.Store.S.Packages[repo] = pkg
	// A version that was published again under the same tag (its manifest
	// digest changed): the deployments made from it follow the new description.
	var stale []string
	for id, d := range g.Store.S.Deployments {
		if d.Repository != repo || d.Phase != "active" {
			continue
		}
		if v, ok := pkg.Versions[d.Version]; ok && known[d.Version] != "" && known[d.Version] != v.ManifestDigest {
			stale = append(stale, id)
		}
	}
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	g.Events.Add(Event{Channel: "gateway", Summary: fmt.Sprintf("application package %s registered (%d versions)", repo, len(pkg.Versions))})
	sort.Strings(stale)
	for _, id := range stale {
		if _, err := g.UpdateDeployment(id, "", nil); err != nil {
			g.Events.Add(Event{Channel: "gateway", Summary: fmt.Sprintf("ApplicationDeployment %s could not follow the re-published %s: %v", id, repo, err)})
		}
	}
	return pkg, nil
}

func (g *Gateway) fetchVersion(repo, tag string) (*AppVersion, error) {
	m, raw, mdig, err := g.Registry.GetManifest(repo, tag)
	if err != nil {
		return nil, err
	}
	if m.MediaType != "" && m.MediaType != oci.MediaManifest {
		return nil, fmt.Errorf("unexpected manifest media type %q", m.MediaType)
	}
	if m.ArtifactType != margo.ArtifactTypeApp {
		return nil, fmt.Errorf("artifactType MUST be %s (got %q)", margo.ArtifactTypeApp, m.ArtifactType)
	}
	if m.Config.MediaType != oci.MediaEmptyConfig {
		return nil, fmt.Errorf("config MUST be the OCI empty config")
	}
	v := &AppVersion{Version: tag, ManifestDigest: mdig, OCIManifest: json.RawMessage(raw), Resources: map[string]Resource{}, FetchedAt: time.Now()}
	var descLayer *oci.Descriptor
	for i := range m.Layers {
		l := m.Layers[i]
		title := l.Annotations[oci.AnnotationTitle]
		switch {
		case l.MediaType == margo.MediaAppDescription:
			descLayer = &m.Layers[i]
		case strings.HasPrefix(l.MediaType, margo.MediaAppIconPrefix):
			v.Resources["icon"] = Resource{Kind: "icon", MediaType: l.MediaType, Digest: l.Digest, Title: title, Size: l.Size}
		case strings.HasPrefix(l.MediaType, margo.MediaAppDescFilePrefix):
			v.Resources["descriptionFile"] = Resource{Kind: "descriptionFile", MediaType: l.MediaType, Digest: l.Digest, Title: title, Size: l.Size}
		case strings.HasPrefix(l.MediaType, margo.MediaAppLicensePrefix):
			v.Resources["licenseFile"] = Resource{Kind: "licenseFile", MediaType: l.MediaType, Digest: l.Digest, Title: title, Size: l.Size}
		case strings.HasPrefix(l.MediaType, margo.MediaAppReleasePrefix):
			v.Resources["releaseNotes"] = Resource{Kind: "releaseNotes", MediaType: l.MediaType, Digest: l.Digest, Title: title, Size: l.Size}
		}
	}
	if descLayer == nil {
		return nil, fmt.Errorf("no layer with media type %s", margo.MediaAppDescription)
	}
	descRaw, err := g.Registry.GetBlob(repo, descLayer.Digest)
	if err != nil {
		return nil, err
	}
	ad, ferrs, err := margo.ParseApplicationDescription(descRaw)
	if err != nil {
		return nil, err
	}
	// hard errors make the package unusable; unknown attributes are reported as warnings
	var hard margo.FieldErrors
	for _, fe := range ferrs {
		if fe.Message == "unknown attribute" {
			v.Warnings = append(v.Warnings, fe)
		} else {
			hard = append(hard, fe)
		}
	}
	if len(hard) > 0 {
		return nil, fmt.Errorf("invalid application description: %s", hard.Error())
	}
	if ad.Metadata.Version != tag {
		return nil, fmt.Errorf("tag %q MUST equal metadata.version %q", tag, ad.Metadata.Version)
	}
	v.Description = ad
	v.DescriptionYAML = string(descRaw)
	for _, r := range v.Resources { // retrieve parts of the Application Package
		b, err := g.Registry.GetBlob(repo, r.Digest)
		if err != nil {
			return nil, err
		}
		g.blobs.Put(r.Digest, b)
	}
	return v, nil
}

func latestVersion(vs map[string]*AppVersion) string {
	keys := make([]string, 0, len(vs))
	for k := range vs {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return versionLess(keys[i], keys[j]) })
	return keys[len(keys)-1]
}

func versionLess(a, b string) bool {
	pa, pb := strings.FieldsFunc(a, sep), strings.FieldsFunc(b, sep)
	for i := 0; i < len(pa) && i < len(pb); i++ {
		na, ea := strconv.Atoi(pa[i])
		nb, eb := strconv.Atoi(pb[i])
		if ea == nil && eb == nil {
			if na != nb {
				return na < nb
			}
			continue
		}
		if pa[i] != pb[i] {
			return pa[i] < pb[i]
		}
	}
	return len(pa) < len(pb)
}

func sep(r rune) bool { return r == '.' || r == '-' || r == '_' || r == '+' }

// PublishPackage implements the App Developer upload workflow (push blobs, push
// the image manifest with the Margo artifactType). Used by the UI "Publish"
// function and by the margo-pkg CLI.
func PublishPackage(c *oci.Client, repo string, descYAML []byte, resources map[string]PackageFile) (string, string, error) {
	ad, ferrs, err := margo.ParseApplicationDescription(descYAML)
	if err != nil {
		return "", "", err
	}
	for _, fe := range ferrs {
		if fe.Message != "unknown attribute" {
			return "", "", fmt.Errorf("invalid application description: %s", ferrs.Error())
		}
	}
	tag := ad.Metadata.Version
	if _, err := c.PushBlob(repo, []byte("{}")); err != nil {
		return "", "", err
	}
	d, err := c.PushBlob(repo, descYAML)
	if err != nil {
		return "", "", err
	}
	man := &oci.Manifest{SchemaVersion: 2, MediaType: oci.MediaManifest, ArtifactType: margo.ArtifactTypeApp, Config: oci.EmptyConfig(),
		Annotations: map[string]string{"org.opencontainers.image.created": time.Now().UTC().Format(time.RFC3339)}}
	man.Layers = append(man.Layers, oci.Descriptor{MediaType: margo.MediaAppDescription, Digest: d.Digest, Size: d.Size,
		Annotations: map[string]string{oci.AnnotationTitle: "margo.yaml"}})
	app := ad.Metadata.Catalog.Application
	kinds := []struct{ kind, ref, prefix string }{}
	if app != nil {
		kinds = append(kinds,
			struct{ kind, ref, prefix string }{"icon", app.Icon, margo.MediaAppIconPrefix},
			struct{ kind, ref, prefix string }{"descriptionFile", app.DescriptionFile, margo.MediaAppDescFilePrefix},
			struct{ kind, ref, prefix string }{"licenseFile", app.LicenseFile, margo.MediaAppLicensePrefix},
			struct{ kind, ref, prefix string }{"releaseNotes", app.ReleaseNotes, margo.MediaAppReleasePrefix})
	}
	for _, k := range kinds {
		if k.ref == "" {
			continue
		}
		f, ok := resources[strings.TrimPrefix(k.ref, "./")]
		if !ok {
			return "", "", fmt.Errorf("resource %s (%s) referenced by the application description is missing", k.kind, k.ref)
		}
		d, err := c.PushBlob(repo, f.Data)
		if err != nil {
			return "", "", err
		}
		man.Layers = append(man.Layers, oci.Descriptor{MediaType: k.prefix + fileFormat(k.ref), Digest: d.Digest, Size: d.Size,
			Annotations: map[string]string{oci.AnnotationTitle: strings.TrimPrefix(k.ref, "./"), margo.AnnotationResource: k.kind}})
	}
	md, err := c.PushManifest(repo, tag, man)
	return tag, md, err
}

type PackageFile struct{ Data []byte }

func fileFormat(name string) string {
	ext := strings.ToLower(name[strings.LastIndex(name, ".")+1:])
	switch ext {
	case "md":
		return "markdown"
	case "jpg":
		return "jpeg"
	case "txt":
		return "plain"
	case "svg":
		return "svg+xml"
	}
	return ext
}
