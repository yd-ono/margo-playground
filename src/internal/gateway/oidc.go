package gateway

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// oidcIssuer is a minimal OpenID Connect issuer used only to authenticate the
// gateway (a service account) to flightctl's OIDC auth provider. It serves the
// discovery document and JWKS; tokens are minted locally.
type oidcIssuer struct {
	issuer string
	key    *rsa.PrivateKey
	kid    string
	mu     sync.Mutex
	tok    string
	exp    time.Time
}

func newOIDCIssuer(dir, issuer string) (*oidcIssuer, error) {
	p := filepath.Join(dir, "oidc-signing.key")
	var key *rsa.PrivateKey
	if b, err := os.ReadFile(p); err == nil {
		blk, _ := pem.Decode(b)
		if blk != nil {
			key, _ = x509.ParsePKCS1PrivateKey(blk.Bytes)
		}
	}
	if key == nil {
		var err error
		key, err = rsa.GenerateKey(rand.Reader, 3072)
		if err != nil {
			return nil, err
		}
		_ = os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0o600)
	}
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	s := sha256.Sum256(der)
	return &oidcIssuer{issuer: strings.TrimSuffix(issuer, "/"), key: key, kid: base64.RawURLEncoding.EncodeToString(s[:8])}, nil
}

func (o *oidcIssuer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/oidc/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]interface{}{
			"issuer": o.issuer, "jwks_uri": o.issuer + "/jwks",
			"authorization_endpoint": o.issuer + "/authorize", "token_endpoint": o.issuer + "/token",
			"response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/oidc/jwks", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]interface{}{"keys": []map[string]string{{
			"kty": "RSA", "use": "sig", "alg": "RS256", "kid": o.kid,
			"n": base64.RawURLEncoding.EncodeToString(o.key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(o.key.E)).Bytes()),
		}}})
	})
	return mux
}

// Token returns a cached service-account token for flightctl.
func (o *oidcIssuer) Token() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.tok != "" && time.Until(o.exp) > 2*time.Minute {
		return o.tok
	}
	now := time.Now()
	o.exp = now.Add(30 * time.Minute)
	hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": o.kid})
	claims, _ := json.Marshal(map[string]interface{}{
		"iss": o.issuer, "sub": "margo-wfm-gateway", "aud": []string{"flightctl-client"},
		"azp": "flightctl-client", "iat": now.Unix(), "nbf": now.Add(-time.Minute).Unix(), "exp": o.exp.Unix(),
		"preferred_username": "margo-wfm-gateway", "roles": []string{"flightctl-admin"},
	})
	signing := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(claims)
	h := sha256.Sum256([]byte(signing))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, o.key, crypto.SHA256, h[:])
	o.tok = signing + "." + base64.RawURLEncoding.EncodeToString(sig)
	return o.tok
}
