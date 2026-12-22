package tlsadmin

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/crypto/acme"
)

func loadOrCreateAccountKey(dir string) (*ecdsa.PrivateKey, error) {
	keyPath := filepath.Join(dir, "acme-account.key")
	if data, err := os.ReadFile(keyPath); err == nil {
		if block, _ := pem.Decode(data); block != nil {
			if key, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
				return key, nil
			}
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	pemData := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})
	if err := os.WriteFile(keyPath, pemData, 0600); err != nil {
		return nil, err
	}
	return key, nil
}

// issueACMECertificate obtains a certificate using ACME HTTP-01 challenges.
func issueACMECertificate(
	ctx context.Context,
	stateDir string,
	domains []string,
	email string,
	directoryURL string,
	httpClient *http.Client,
	setChallenge func(token, response string),
	clearChallenges func(),
) (string, string, error) {
	acctKey, err := loadOrCreateAccountKey(stateDir)
	if err != nil {
		return "", "", storage.Failed("acme_account_failed")
	}
	if directoryURL == "" {
		directoryURL = LetsEncryptProductionURL
	}
	client := &acme.Client{
		Key:          acctKey,
		DirectoryURL: directoryURL,
		HTTPClient:   httpClient,
	}

	acct := &acme.Account{}
	if email != "" {
		acct.Contact = []string{"mailto:" + email}
	}
	if _, err := client.Register(ctx, acct, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return "", "", storage.Failed("acme_register_failed")
	}

	order, err := client.AuthorizeOrder(ctx, acme.DomainIDs(domains...))
	if err != nil {
		return "", "", storage.Failed("acme_order_failed")
	}

	defer clearChallenges()
	for _, authzURL := range order.AuthzURLs {
		authz, err := client.GetAuthorization(ctx, authzURL)
		if err != nil {
			return "", "", storage.Failed("acme_authorization_failed")
		}
		if authz.Status == acme.StatusValid {
			continue
		}
		var chosen *acme.Challenge
		for _, ch := range authz.Challenges {
			if ch.Type == "http-01" {
				chosen = ch
				break
			}
		}
		if chosen == nil {
			return "", "", storage.Failed("acme_challenge_unavailable")
		}
		resp, err := client.HTTP01ChallengeResponse(chosen.Token)
		if err != nil {
			return "", "", storage.Failed("acme_challenge_failed")
		}
		setChallenge(chosen.Token, resp)
		if _, err := client.Accept(ctx, chosen); err != nil {
			return "", "", storage.Failed("acme_challenge_failed")
		}
		if _, err := client.WaitAuthorization(ctx, authz.URI); err != nil {
			return "", "", storage.Failed("acme_challenge_failed")
		}
	}

	certKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", storage.Failed("tls_cert_generate_failed")
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject:  pkix.Name{CommonName: domains[0]},
		DNSNames: domains,
	}, certKey)
	if err != nil {
		return "", "", storage.Failed("tls_cert_generate_failed")
	}

	waitCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	order, err = client.WaitOrder(waitCtx, order.URI)
	if err != nil {
		return "", "", storage.Failed("acme_order_failed")
	}
	derChain, _, err := client.CreateOrderCert(waitCtx, order.FinalizeURL, csrDER, true)
	if err != nil || len(derChain) == 0 {
		return "", "", storage.Failed("acme_finalize_failed")
	}

	var certBuf bytes.Buffer
	for _, der := range derChain {
		if err := pem.Encode(&certBuf, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
			return "", "", storage.Failed("tls_cert_generate_failed")
		}
	}
	keyDER, err := x509.MarshalECPrivateKey(certKey)
	if err != nil {
		return "", "", storage.Failed("tls_cert_generate_failed")
	}
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	return certBuf.String(), keyPEM, nil
}
