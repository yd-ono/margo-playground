package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
)

// AppVersion is one Application Package version retrieved from the registry.
type AppVersion struct {
	Version         string                        `json:"version"`
	ManifestDigest  string                        `json:"manifestDigest"`
	OCIManifest     json.RawMessage               `json:"ociManifest"`
	DescriptionYAML string                        `json:"descriptionYaml"`
	Description     *margo.ApplicationDescription `json:"description"`
	Resources       map[string]Resource           `json:"resources"` // icon, descriptionFile, licenseFile, releaseNotes
	Warnings        []margo.FieldError            `json:"warnings,omitempty"`
	FetchedAt       time.Time                     `json:"fetchedAt"`
}

type Resource struct {
	Kind      string `json:"kind"`
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Title     string `json:"title"`
	Size      int64  `json:"size"`
}

// AppPackage is an Application Package repository registered with the WFM.
type AppPackage struct {
	Repository   string                 `json:"repository"` // {name} in the Application Registry
	Registry     string                 `json:"registry"`
	AppID        string                 `json:"appId"`
	Versions     map[string]*AppVersion `json:"versions"`
	Latest       string                 `json:"latest"`
	RegisteredAt time.Time              `json:"registeredAt"`
	Error        string                 `json:"error,omitempty"`
}

// ClientRecord is a WFM Client relationship (accepted-client policy entry).
type ClientRecord struct {
	ClientID        string            `json:"clientId"` // wfm-client-id
	SPIFFEID        string            `json:"spiffeId"`
	Status          string            `json:"status"` // active | retired
	FlightctlDevice string            `json:"flightctlDevice,omitempty"`
	Address         string            `json:"address,omitempty"` // maintenance address (standalone terminal)
	Role            string            `json:"role"`              // device | gateway
	CreatedAt       time.Time         `json:"createdAt"`
	SVIDNotAfter    time.Time         `json:"svidNotAfter"`
	SVIDSerial      string            `json:"svidSerial"`
	Settings        ClientSettings    `json:"settings"`
	Labels          map[string]string `json:"labels,omitempty"`
	LastSeen        time.Time         `json:"lastSeen"`
	LastManifestGet time.Time         `json:"lastManifestGet"`
	LastETagServed  string            `json:"lastEtagServed"`

	// State manifest sequence (per client, spans all its devices)
	ManifestVersion uint64          `json:"manifestVersion"`
	ManifestJSON    string          `json:"manifestJson,omitempty"` // exact served bytes (never re-serialized)
	ManifestETag    string          `json:"manifestEtag"`
	ManifestKey     string          `json:"manifestKey"` // fingerprint of the deployment set
	ManifestHistory []ManifestEvent `json:"manifestHistory"`
	Bundles         []string        `json:"bundles"` // recent bundle digests served to this client

	ObservabilityExport bool `json:"observabilityExport"`

	// zero-touch onboarding: the manufacturer credential the device onboarded with
	ZTP *ZTPIdentity `json:"ztp,omitempty"`

	// MIAF credential acquisition (installed | enrolled)
	AcquisitionMode   string     `json:"acquisitionMode"`
	EnrollTokenHash   string     `json:"enrollTokenHash,omitempty"` // one-time enrollment authorization (sha256)
	EnrollToken       string     `json:"enrollToken,omitempty"`     // delivered via the provisioning channel until consumed
	EnrollTokenIssued time.Time  `json:"enrollTokenIssued,omitempty"`
	RenewAfter        time.Time  `json:"renewAfter,omitempty"` // client re-enrolls when its SVID is older
	SVIDIssuedAt      time.Time  `json:"svidIssuedAt,omitempty"`
	SVIDAnchor        string     `json:"svidAnchor,omitempty"` // fingerprint of the trust anchor the SVID chains to
	SVIDChainPEM      string     `json:"svidChainPem,omitempty"`
	LastCSR           string     `json:"lastCsr,omitempty"`
	IssuanceHistory   []Issuance `json:"issuanceHistory,omitempty"`
	BundleSeqSeen     uint64     `json:"bundleSeqSeen"`
	BundleFetchedAt   time.Time  `json:"bundleFetchedAt,omitempty"`
}

// clearTargetsLocked forgets the profiles a client reported earlier (a device
// that changes how it is managed reports, or gets derived, anew).
func (st *Store) clearTargetsLocked(clientID string) {
	for k, t := range st.S.Targets {
		if t.ClientID == clientID {
			delete(st.S.Targets, k)
		}
	}
}

// Adapted reports whether the WFM-client role of this device is played by the
// gateway's flightctl adapter (flightctl mode: no Margo client on the device).
func (c *ClientRecord) Adapted() bool { return c.FlightctlDevice != "" }

// Issuance records one X.509-SVID issued to a client.
type Issuance struct {
	At       time.Time `json:"at"`
	Mode     string    `json:"mode"` // installed | enrolled | renewal | manual
	Serial   string    `json:"serial"`
	NotAfter time.Time `json:"notAfter"`
	Anchor   string    `json:"anchor"` // anchor subject CN
}

type ManifestEvent struct {
	Version     uint64    `json:"version"`
	ETag        string    `json:"etag"`
	Deployments int       `json:"deployments"`
	At          time.Time `json:"at"`
}

// ClientSettings are the end-user configurable extended-downtime settings.
type ClientSettings struct {
	PollingIntervalSeconds int              `json:"pollingIntervalSeconds" yaml:"pollingIntervalSeconds"` // polling interval rate
	PollingWindows         []TimeWindow     `json:"pollingWindows" yaml:"pollingWindows"`                 // polling interval period (hours to check)
	Downtime               []DowntimeWindow `json:"downtime" yaml:"downtime"`                             // known downtime: no retries, errors ignored
	DeclaredPeripherals    []map[string]any `json:"declaredPeripherals,omitempty" yaml:"declaredPeripherals,omitempty"`
	DeclaredInterfaces     []string         `json:"declaredInterfaces,omitempty" yaml:"declaredInterfaces,omitempty"`
	Children               []ChildTarget    `json:"children,omitempty" yaml:"children,omitempty"` // see-thru gateway children
	GatewayHostsWorkloads  bool             `json:"gatewayHostsWorkloads" yaml:"gatewayHostsWorkloads"`
}

type TimeWindow struct {
	Start string `json:"start" yaml:"start"` // HH:MM
	End   string `json:"end" yaml:"end"`
}

type DowntimeWindow struct {
	Start  time.Time `json:"start" yaml:"start"`
	End    time.Time `json:"end" yaml:"end"`
	Reason string    `json:"reason,omitempty" yaml:"reason,omitempty"`
}

type ChildTarget struct {
	ID          string           `json:"id" yaml:"id"`
	Vendor      string           `json:"vendor" yaml:"vendor"`
	Model       string           `json:"model" yaml:"model"`
	Serial      string           `json:"serial" yaml:"serial"`
	Cores       float64          `json:"cores" yaml:"cores"`
	MemoryGiB   float64          `json:"memoryGiB" yaml:"memoryGiB"`
	StorageGiB  float64          `json:"storageGiB" yaml:"storageGiB"`
	Peripherals []map[string]any `json:"peripherals,omitempty" yaml:"peripherals,omitempty"`
	Reachable   bool             `json:"reachable" yaml:"reachable"`
}

// TargetRecord is a workload target with its reported profile. The key is
// clientId + "|" + workloadTargetId (a workloadTargetId is scoped to one client).
type TargetRecord struct {
	ClientID         string                 `json:"clientId"`
	WorkloadTargetID string                 `json:"workloadTargetId"` // as reported in the route, e.g. gw-01/sensor-a
	Parent           string                 `json:"parent,omitempty"`
	Profile          margo.Profile          `json:"profile"`
	Extensions       map[string]interface{} `json:"extensions,omitempty"`
	Mapping          json.RawMessage        `json:"mapping,omitempty"` // profile mapping (informative)
	CreatedAt        time.Time              `json:"createdAt"`
	UpdatedAt        time.Time              `json:"updatedAt"`
	Revision         int                    `json:"revision"`
}

// DeploymentRecord is an ApplicationDeployment managed by the WFM.
type DeploymentRecord struct {
	ID               string                          `json:"id"`
	ClientID         string                          `json:"clientId"`
	WorkloadTargetID string                          `json:"workloadTargetId"` // metadata.workloadTargetId (may end with /*)
	AppID            string                          `json:"appId"`
	Repository       string                          `json:"repository"`
	Version          string                          `json:"version"`
	ProfileID        string                          `json:"profileId"`
	ProfileKey       string                          `json:"profileKey"`
	UserValues       map[string]interface{}          `json:"userValues"`
	Doc              *margo.ApplicationDeployment    `json:"doc"`
	YAML             string                          `json:"yaml"`
	Digest           string                          `json:"digest"`
	Digests          []string                        `json:"digests"` // all revisions (content-addressed, immutable)
	Phase            string                          `json:"phase"`   // active | deleting | deleted
	CreatedAt        time.Time                       `json:"createdAt"`
	UpdatedAt        time.Time                       `json:"updatedAt"`
	Revision         int                             `json:"revision"`
	Status           *margo.DeploymentStatusManifest `json:"status,omitempty"`
	StatusAt         time.Time                       `json:"statusAt"`
	StatusHistory    []StatusEvent                   `json:"statusHistory"`
	Placement        *margo.PlacementResult          `json:"placement,omitempty"`
	Conflicts        []PortConflict                  `json:"conflicts,omitempty"`     // preview only
	AutoPurge        bool                            `json:"autoPurge,omitempty"`     // purge once the client reports removed (demo reset)
	DeletedAt        time.Time                       `json:"deletedAt,omitempty"`     // when it left the desired state
	RemovalSeenAt    time.Time                       `json:"removalSeenAt,omitempty"` // first manifest fetch without it after DeletedAt
	PolicyID         string                          `json:"policyId,omitempty"`      // owned by a fleet policy (fleet.go)
	Southbound       SouthboundState                 `json:"southbound"`
}

type StatusEvent struct {
	At                     time.Time `json:"at"`
	State                  string    `json:"state"`
	AdoptedManifestVersion uint64    `json:"adoptedManifestVersion"`
	WorkloadTargetID       string    `json:"workloadTargetId,omitempty"`
	Error                  string    `json:"error,omitempty"`
	Components             string    `json:"components"`
}

// SouthboundState tracks the translation of a deployment into flightctl.
type SouthboundState struct {
	Mode     string    `json:"mode"` // flightctl | gateway-delegated
	Device   string    `json:"device,omitempty"`
	Apps     []string  `json:"apps,omitempty"`
	Synced   bool      `json:"synced"`
	Error    string    `json:"error,omitempty"`
	SyncedAt time.Time `json:"syncedAt"`
	// manifestVersion that was current when this revision was handed to
	// flightctl: the version the flightctl adapter reports as adopted
	ManifestVersion uint64 `json:"manifestVersion,omitempty"`
	Digest          string `json:"digest,omitempty"` // revision handed to flightctl
}

// State is everything the gateway persists.
type State struct {
	Packages    map[string]*AppPackage       `json:"packages"`
	Clients     map[string]*ClientRecord     `json:"clients"`
	Targets     map[string]*TargetRecord     `json:"targets"`
	Deployments map[string]*DeploymentRecord `json:"deployments"`
	BundleSeq   uint64                       `json:"bundleSeq"`
	// zero-touch onboarding (ztp.go)
	Manufacturers map[string]*Manufacturer   `json:"manufacturers,omitempty"`
	Claims        map[string]*DeviceClaim    `json:"claims,omitempty"`
	Attempts      map[string]*OnboardAttempt `json:"attempts,omitempty"`
	// fleet automation (fleet.go)
	Policies map[string]*FleetPolicy `json:"policies,omitempty"`
	Settings GlobalSettings          `json:"settings"`
}

type GlobalSettings struct {
	AutoApproveEnrollment bool     `json:"autoApproveEnrollment"`
	MaintenanceMode       bool     `json:"maintenanceMode"` // WFM answers 503 + Retry-After
	RateLimitPerMinute    int      `json:"rateLimitPerMinute"`
	MISSequence           uint64   `json:"misSequence"`
	BundleRefreshHint     int      `json:"bundleRefreshHint"`  // spiffe_refresh_hint (seconds)
	DefaultAcquisition    string   `json:"defaultAcquisition"` // installed | enrolled
	SVIDLifetimeHours     int      `json:"svidLifetimeHours"`
	Rotation              Rotation `json:"rotation"`
}

// Rotation tracks the trust anchor rotation playbook (identity-lifecycle).
type Rotation struct {
	Phase        string          `json:"phase"` // idle | published | switched
	StartedAt    time.Time       `json:"startedAt,omitempty"`
	PublishedSeq uint64          `json:"publishedSeq,omitempty"`
	SwitchedAt   time.Time       `json:"switchedAt,omitempty"`
	OldAnchor    string          `json:"oldAnchor,omitempty"` // fingerprint
	NewAnchor    string          `json:"newAnchor,omitempty"`
	History      []RotationEvent `json:"history,omitempty"`
}

type RotationEvent struct {
	At     time.Time `json:"at"`
	Step   string    `json:"step"`
	Detail string    `json:"detail"`
}

type Store struct {
	mu   sync.RWMutex
	path string
	S    State
}

func OpenStore(dir string) (*Store, error) {
	st := &Store{path: filepath.Join(dir, "state.json")}
	st.S = State{Packages: map[string]*AppPackage{}, Clients: map[string]*ClientRecord{},
		Targets: map[string]*TargetRecord{}, Deployments: map[string]*DeploymentRecord{},
		Settings: GlobalSettings{RateLimitPerMinute: 120, MISSequence: 1}}
	b, err := os.ReadFile(st.path)
	if err == nil {
		if err := json.Unmarshal(margo.UpgradeStoredJSON(b), &st.S); err != nil {
			return nil, err
		}
	}
	if st.S.Manufacturers == nil {
		st.S.Manufacturers = map[string]*Manufacturer{}
	}
	if st.S.Claims == nil {
		st.S.Claims = map[string]*DeviceClaim{}
	}
	if st.S.Attempts == nil {
		st.S.Attempts = map[string]*OnboardAttempt{}
	}
	if st.S.Policies == nil {
		st.S.Policies = map[string]*FleetPolicy{}
	}
	gs := &st.S.Settings
	if gs.BundleRefreshHint <= 0 {
		gs.BundleRefreshHint = 300
	}
	if gs.DefaultAcquisition == "" {
		gs.DefaultAcquisition = "enrolled"
	}
	if gs.SVIDLifetimeHours <= 0 {
		gs.SVIDLifetimeHours = 24
	}
	if gs.Rotation.Phase == "" {
		gs.Rotation.Phase = "idle"
	}
	return st, nil
}

func (s *Store) Lock()    { s.mu.Lock() }
func (s *Store) Unlock()  { s.mu.Unlock() }
func (s *Store) RLock()   { s.mu.RLock() }
func (s *Store) RUnlock() { s.mu.RUnlock() }

// SaveLocked writes the state; the caller holds the write lock.
func (s *Store) SaveLocked() error {
	b, err := json.MarshalIndent(&s.S, "", " ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func TargetKey(client, target string) string { return client + "|" + target }
