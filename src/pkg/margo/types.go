// Package margo contains the Margo specification data model (Application
// Description, ApplicationDeployment, Profile, State Manifest, Deployment Status,
// RFC 9457 problem details) together with validation and placement matching.
package margo

// ---------------------------------------------------------------------------
// Application Description (applications/application-description)
// ---------------------------------------------------------------------------

type ApplicationDescription struct {
	APIVersion         string                 `yaml:"apiVersion" json:"apiVersion"`
	ID                 string                 `yaml:"id" json:"id"`
	Metadata           Metadata               `yaml:"metadata" json:"metadata"`
	DeploymentProfiles []DeploymentProfile    `yaml:"deploymentProfiles" json:"deploymentProfiles"`
	Parameters         map[string]Parameter   `yaml:"parameters,omitempty" json:"parameters,omitempty"`
	Configuration      *Configuration         `yaml:"configuration,omitempty" json:"configuration,omitempty"`
	Extra              map[string]interface{} `yaml:",inline" json:"-"` // x-*-extensions (WFM-targeted) and unknown keys
	WFMExtensions      map[string]interface{} `yaml:"-" json:"wfmExtensions,omitempty"`
}

type Metadata struct {
	Name        string  `yaml:"name" json:"name"`
	Description string  `yaml:"description,omitempty" json:"description,omitempty"`
	Version     string  `yaml:"version" json:"version"`
	Catalog     Catalog `yaml:"catalog" json:"catalog"`
}

type Catalog struct {
	Application  *ApplicationMetadata `yaml:"application,omitempty" json:"application,omitempty"`
	Author       []Author             `yaml:"author,omitempty" json:"author,omitempty"`
	Organization []Organization       `yaml:"organization" json:"organization"`
}

type ApplicationMetadata struct {
	DescriptionFile string   `yaml:"descriptionFile,omitempty" json:"descriptionFile,omitempty"`
	Icon            string   `yaml:"icon,omitempty" json:"icon,omitempty"`
	LicenseFile     string   `yaml:"licenseFile,omitempty" json:"licenseFile,omitempty"`
	ReleaseNotes    string   `yaml:"releaseNotes,omitempty" json:"releaseNotes,omitempty"`
	Site            string   `yaml:"site,omitempty" json:"site,omitempty"`
	Tagline         string   `yaml:"tagline,omitempty" json:"tagline,omitempty"`
	Tags            []string `yaml:"tags,omitempty" json:"tags,omitempty"`
}

type Author struct {
	Name  string `yaml:"name,omitempty" json:"name,omitempty"`
	Email string `yaml:"email,omitempty" json:"email,omitempty"`
}

type Organization struct {
	Name string `yaml:"name" json:"name"`
	Site string `yaml:"site,omitempty" json:"site,omitempty"`
}

type DeploymentProfile struct {
	Key                  string                 `yaml:"key" json:"key"`
	ID                   string                 `yaml:"id,omitempty" json:"id,omitempty"`
	Description          string                 `yaml:"description,omitempty" json:"description,omitempty"`
	Components           []Component            `yaml:"components" json:"components"`
	PlacementConstraints []PlacementConstraints `yaml:"placementConstraints,omitempty" json:"placementConstraints,omitempty"`
	Extensions           map[string]interface{} `yaml:",inline" json:"extensions,omitempty"` // device-targeted, propagated
}

type Component struct {
	Name       string                 `yaml:"name" json:"name"`
	Properties ComponentProperties    `yaml:"properties" json:"properties"`
	Extensions map[string]interface{} `yaml:",inline" json:"extensions,omitempty"` // device-targeted, propagated
}

type ComponentProperties struct {
	Repository string `yaml:"repository" json:"repository"`
	Revision   string `yaml:"revision" json:"revision"`
	Wait       *bool  `yaml:"wait,omitempty" json:"wait,omitempty"`
	Timeout    string `yaml:"timeout,omitempty" json:"timeout,omitempty"`
}

type PlacementConstraints struct {
	MatchExpressions []MatchExpression `yaml:"matchExpressions" json:"matchExpressions"`
}

type MatchExpression struct {
	Key          string        `yaml:"key" json:"key"`
	Property     string        `yaml:"property,omitempty" json:"property,omitempty"`
	Operator     string        `yaml:"operator" json:"operator"`
	Values       []interface{} `yaml:"values,omitempty" json:"values,omitempty"`
	ItemSelector *ItemSelector `yaml:"itemSelector,omitempty" json:"itemSelector,omitempty"`
}

type ItemSelector struct {
	MatchExpressions []ItemMatchExpression `yaml:"matchExpressions" json:"matchExpressions"`
}

type ItemMatchExpression struct {
	Property string        `yaml:"property" json:"property"`
	Operator string        `yaml:"operator" json:"operator"`
	Values   []interface{} `yaml:"values,omitempty" json:"values,omitempty"`
}

type Parameter struct {
	Value   interface{} `yaml:"value,omitempty" json:"value,omitempty"`
	Targets []Target    `yaml:"targets" json:"targets"`
}

type Target struct {
	Pointer    string   `yaml:"pointer" json:"pointer"`
	Components []string `yaml:"components" json:"components"`
}

type Configuration struct {
	Sections []Section `yaml:"sections" json:"sections"`
	Schema   []Schema  `yaml:"schema" json:"schema"`
}

type Section struct {
	Name     string    `yaml:"name" json:"name"`
	Settings []Setting `yaml:"settings" json:"settings"`
}

type Setting struct {
	Parameter   string `yaml:"parameter" json:"parameter"`
	Name        string `yaml:"name" json:"name"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Immutable   bool   `yaml:"immutable,omitempty" json:"immutable,omitempty"`
	Schema      string `yaml:"schema" json:"schema"`
}

// Schema is the union of the Text/Boolean/NumericInteger/NumericDouble/Select
// validation schemas (the data type decides which rules apply).
type Schema struct {
	Name         string        `yaml:"name" json:"name"`
	DataType     string        `yaml:"dataType" json:"dataType"`
	AllowEmpty   bool          `yaml:"allowEmpty,omitempty" json:"allowEmpty,omitempty"`
	MinLength    *int          `yaml:"minLength,omitempty" json:"minLength,omitempty"`
	MaxLength    *int          `yaml:"maxLength,omitempty" json:"maxLength,omitempty"`
	RegexMatch   string        `yaml:"regexMatch,omitempty" json:"regexMatch,omitempty"`
	MinValue     *float64      `yaml:"minValue,omitempty" json:"minValue,omitempty"`
	MaxValue     *float64      `yaml:"maxValue,omitempty" json:"maxValue,omitempty"`
	MinPrecision *int          `yaml:"minPrecision,omitempty" json:"minPrecision,omitempty"`
	MaxPrecision *int          `yaml:"maxPrecision,omitempty" json:"maxPrecision,omitempty"`
	Multiselect  bool          `yaml:"multiselect,omitempty" json:"multiselect,omitempty"`
	Options      []interface{} `yaml:"options,omitempty" json:"options,omitempty"`
}

// ---------------------------------------------------------------------------
// ApplicationDeployment (margo-management-interface/desired-state)
// ---------------------------------------------------------------------------

type ApplicationDeployment struct {
	ID       string                    `yaml:"id" json:"id"`
	Metadata DeploymentMetadata        `yaml:"metadata" json:"metadata"`
	Spec     ApplicationDeploymentSpec `yaml:"spec" json:"spec"`
}

type DeploymentMetadata struct {
	Name             string            `yaml:"name" json:"name"`
	Namespace        string            `yaml:"namespace" json:"namespace"`
	WorkloadTargetID string            `yaml:"workloadTargetId" json:"workloadTargetId"`
	Labels           map[string]string `yaml:"labels,omitempty" json:"labels,omitempty"`
	Annotations      map[string]string `yaml:"annotations,omitempty" json:"annotations,omitempty"`
}

type ApplicationDeploymentSpec struct {
	ApplicationID     string                    `yaml:"applicationId" json:"applicationId"`
	DeploymentProfile DeploymentProfileRef      `yaml:"deploymentProfile" json:"deploymentProfile"`
	Parameters        map[string]ParameterValue `yaml:"parameters,omitempty" json:"parameters,omitempty"`
}

// DeploymentProfileRef is the deployment profile as carried in the
// ApplicationDeployment (no id/description; device extensions propagated).
type DeploymentProfileRef struct {
	Key                  string                 `yaml:"key" json:"key"`
	Components           []Component            `yaml:"components" json:"components"`
	PlacementConstraints []PlacementConstraints `yaml:"placementConstraints,omitempty" json:"placementConstraints,omitempty"`
	Extensions           map[string]interface{} `yaml:",inline" json:"extensions,omitempty"`
}

type ParameterValue struct {
	Value   interface{} `yaml:"value" json:"value"`
	Targets []Target    `yaml:"targets" json:"targets"`
}

// ---------------------------------------------------------------------------
// Workload Management API payloads
// ---------------------------------------------------------------------------

type Profile struct {
	Characteristics []Characteristic       `json:"characteristics"`
	Extensions      map[string]interface{} `json:"-"`
}

type Characteristic struct {
	Key        string      `json:"key"`
	Properties interface{} `json:"properties"`
}

type DeploymentBundleRef struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
	URL       string `json:"url"`
}

type DeploymentManifestRef struct {
	DeploymentID string `json:"deploymentId"`
	Digest       string `json:"digest"`
	SizeBytes    int64  `json:"sizeBytes,omitempty"`
	URL          string `json:"url"`
}

type StateManifest struct {
	ManifestVersion uint64                  `json:"manifestVersion"`
	Bundle          *DeploymentBundleRef    `json:"bundle"` // MUST be present (null when no deployments)
	Deployments     []DeploymentManifestRef `json:"deployments"`
}

type StatusError struct {
	Code    string `json:"code,omitempty"`
	Source  string `json:"source,omitempty"`
	Message string `json:"message,omitempty"`
}

type ComponentStatus struct {
	Name  string       `json:"name"`
	State string       `json:"state"`
	Error *StatusError `json:"error,omitempty"`
}

type OverallStatus struct {
	State string       `json:"state"`
	Error *StatusError `json:"error,omitempty"`
}

type DeploymentStatusManifest struct {
	DeploymentID           string            `json:"deploymentId"`
	WorkloadTargetID       string            `json:"workloadTargetId"`
	AdoptedManifestVersion uint64            `json:"adoptedManifestVersion"`
	Status                 OverallStatus     `json:"status"`
	Components             []ComponentStatus `json:"components"`
}

// Deployment states (deployment-status).
const (
	StatePending    = "pending"
	StateInstalling = "installing"
	StateInstalled  = "installed"
	StateFailed     = "failed"
	StateRemoving   = "removing"
	StateRemoved    = "removed"
)

var ValidStates = map[string]bool{StatePending: true, StateInstalling: true, StateInstalled: true,
	StateFailed: true, StateRemoving: true, StateRemoved: true}

// statePrecedence: failed > removing > installing > pending > removed > installed
var statePrecedence = map[string]int{StateFailed: 6, StateRemoving: 5, StateInstalling: 4, StatePending: 3, StateRemoved: 2, StateInstalled: 1}

// AggregateState returns the most severe of the component states.
func AggregateState(states []string) string {
	best, bestP := StateInstalled, 0
	for _, s := range states {
		if p := statePrecedence[s]; p > bestP {
			best, bestP = s, p
		}
	}
	if bestP == 0 {
		return StatePending
	}
	return best
}

// Reserved gateway-generated error codes.
const (
	ErrCodeUnknownChild           = "101"
	ErrCodeChildUnreachable       = "102"
	ErrCodeAutonomousNotSupported = "103"
)

// Media types and well-known values.
const (
	MediaManifestV1        = "application/vnd.margo.manifest.v1+json"
	MediaBundleV1          = "application/vnd.margo.bundle.v1+tar+gzip"
	MediaProblem           = "application/problem+json"
	ArtifactTypeApp        = "application/vnd.margo.app.v1+json"
	MediaAppDescription    = "application/vnd.margo.app.description.v1+yaml"
	MediaAppIconPrefix     = "application/vnd.margo.app.icon.v1+"
	MediaAppDescFilePrefix = "application/vnd.margo.app.descriptionFile.v1+"
	MediaAppLicensePrefix  = "application/vnd.margo.app.licenseFile.v1+"
	MediaAppReleasePrefix  = "application/vnd.margo.app.releaseNotes.v1+"
	ArtifactTypeCompose    = "application/vnd.org.margo.component.compose+json"
	MediaComposeArchive    = "application/vnd.org.margo.component.compose.tar+gzip"
	AnnotationResource     = "org.margo.app.resource"
	DeploymentKeyHelm      = "margo.org/deployment/helm"
	DeploymentKeyCompose   = "margo.org/deployment/compose"
)

// Characteristics this Playground defines itself. They are not part of the
// Margo specification (Preview Release 4 defines no nameplate or services
// characteristic), so they carry the Playground's own x-margo-demo name.
const (
	CharNameplate = "x-margo-demo/nameplate" // vendor, modelNumber, serialNumber
	CharServices  = "x-margo-demo/services"  // otelCollector: an OTEL collector is present
)
