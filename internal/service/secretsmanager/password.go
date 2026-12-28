package secretsmanager

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"net/http"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

const (
	defaultPasswordLength = 32
	maxPasswordLength     = 4096
	maxExcludeLength      = 4096
	punctuation           = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"
)

// GetRandomPassword handles the GetRandomPassword action.
func (s *Service) GetRandomPassword(w http.ResponseWriter, r *http.Request) {
	var req GetRandomPasswordRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeSecretsManagerError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	password, err := generateRandomPassword(&req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, GetRandomPasswordResponse{
		RandomPassword: password,
	})
}

// generateRandomPassword generates a random password based on the request parameters.
//
// Unless RequireEachIncludedType is false, the password has a character of
// every included type; a space is not one of them. A request that leaves only
// the space, or nothing, is refused.
func generateRandomPassword(req *GetRandomPasswordRequest) (string, error) {
	length := int64(defaultPasswordLength)
	if req.PasswordLength != nil {
		length = *req.PasswordLength
	}

	if length < 1 || length > maxPasswordLength {
		return "", newError(errInvalidParameter, "password length must be between 1 and %d", maxPasswordLength)
	}

	if longerThan(req.ExcludeCharacters, maxExcludeLength) {
		return "", newError(errInvalidParameter, "ExcludeCharacters must be at most %d characters", maxExcludeLength)
	}

	types := characterTypes(req)
	if len(types) == 0 {
		return "", newError(errInvalidRequest, "All characters have been excluded from selection.")
	}

	charset := strings.Join(types, "")

	if req.IncludeSpace && !strings.Contains(req.ExcludeCharacters, " ") {
		charset += " "
	}

	var required []string
	if req.RequireEachIncludedType == nil || *req.RequireEachIncludedType {
		required = types
	}

	if int(length) < len(required) {
		return "", newError(errInvalidParameter, "Password length is too short based on the required types.")
	}

	password, err := randomPassword(charset, required, int(length))
	if err != nil {
		return "", fmt.Errorf("failed to generate password: %w", err)
	}

	return password, nil
}

// characterTypes returns the characters of each included type that
// ExcludeCharacters leaves, omitting the types it empties.
func characterTypes(req *GetRandomPasswordRequest) []string {
	all := []struct {
		excluded bool
		chars    string
	}{
		{req.ExcludeUppercase, "ABCDEFGHIJKLMNOPQRSTUVWXYZ"},
		{req.ExcludeLowercase, "abcdefghijklmnopqrstuvwxyz"},
		{req.ExcludeNumbers, "0123456789"},
		{req.ExcludePunctuation, punctuation},
	}

	keep := func(r rune) rune {
		if strings.ContainsRune(req.ExcludeCharacters, r) {
			return -1
		}

		return r
	}

	var types []string

	for _, typ := range all {
		if chars := strings.Map(keep, typ.chars); !typ.excluded && chars != "" {
			types = append(types, chars)
		}
	}

	return types
}

// randomPassword returns length random characters of charset, among them one
// from each set in required, in random order.
func randomPassword(charset string, required []string, length int) (string, error) {
	result := make([]byte, length)

	for i := range result {
		from := charset
		if i < len(required) {
			from = required[i]
		}

		n, err := randomIndex(len(from))
		if err != nil {
			return "", err
		}

		result[i] = from[n]
	}

	// The required characters must not sit at predictable positions.
	for i := len(result) - 1; i > 0; i-- {
		j, err := randomIndex(i + 1)
		if err != nil {
			return "", err
		}

		result[i], result[j] = result[j], result[i]
	}

	return string(result), nil
}

// randomIndex returns a cryptographically random number in [0, n).
func randomIndex(n int) (int, error) {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0, fmt.Errorf("failed to generate random number: %w", err)
	}

	return int(v.Int64()), nil
}
