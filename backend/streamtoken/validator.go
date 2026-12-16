package streamtoken

import (
	"fmt"
	"time"

	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwt"
)

// Claim names shared by the signer and the validator.
const (
	claimBase     = "base"
	claimProvider = "provider"
	claimLive     = "live"
	claimOrigin   = "origin"
)

// Validator verifies HS256 stream tokens against a shared secret.
type Validator struct {
	secret []byte
	issuer string
}

// NewValidator returns a validator; issuer is checked only when non-empty.
func NewValidator(secret, issuer string) (*Validator, error) {
	if secret == "" {
		return nil, fmt.Errorf("jwt secret is empty")
	}
	return &Validator{
		secret: []byte(secret),
		issuer: issuer,
	}, nil
}

// Claims are the authorization details carried by a validated stream token.
type Claims struct {
	// Base is the path-prefix the token authorizes.
	Base string
	// Provider names the upstream CDN; ProviderUnspecified when the claim is
	// absent, in which case callers fall back to the configured default.
	Provider Provider
	// Origin names where the stream's files live; OriginMediaPackage when absent.
	Origin Origin
	// Live is true for livestream tokens, false for VOD.
	Live bool
	// Exp is the token's expiry; zero when the token has no `exp` claim.
	Exp time.Time
}

// Validate parses and verifies the token, then returns its claims.
func (v *Validator) Validate(token string) (Claims, error) {
	opts := []jwt.ParseOption{
		jwt.WithKey(jwa.HS256, v.secret),
		jwt.WithValidate(true),
		jwt.WithAcceptableSkew(time.Minute),
	}

	if v.issuer != "" {
		opts = append(opts, jwt.WithIssuer(v.issuer))
	}

	tok, err := jwt.Parse([]byte(token), opts...)
	if err != nil {
		return Claims{}, err
	}

	raw, ok := tok.Get(claimBase)
	if !ok {
		return Claims{}, fmt.Errorf("missing base claim")
	}
	baseStr, ok := raw.(string)
	if !ok || baseStr == "" {
		return Claims{}, fmt.Errorf("base claim is not a non-empty string")
	}

	out := Claims{Base: baseStr, Exp: tok.Expiration()}

	if rawProv, ok := tok.Get(claimProvider); ok {
		s, ok := rawProv.(string)
		if !ok {
			return Claims{}, fmt.Errorf("provider claim is not a string")
		}
		out.Provider = Provider(s)
	}

	if rawOrigin, ok := tok.Get(claimOrigin); ok {
		s, ok := rawOrigin.(string)
		if !ok {
			return Claims{}, fmt.Errorf("origin claim is not a string")
		}
		out.Origin = Origin(s)
	}

	if rawLive, ok := tok.Get(claimLive); ok {
		b, ok := rawLive.(bool)
		if !ok {
			return Claims{}, fmt.Errorf("live claim is not a bool")
		}
		out.Live = b
	}

	return out, nil
}
