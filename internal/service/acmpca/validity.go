package acmpca

import (
	"strconv"
	"time"
)

// Validity types.
const (
	validityDays     = "DAYS"
	validityMonths   = "MONTHS"
	validityYears    = "YEARS"
	validityAbsolute = "ABSOLUTE"
	validityEndDate  = "END_DATE"
)

// Layouts of an END_DATE value: UTCTime (YYMMDDHHMMSS) and GeneralizedTime
// (YYYYMMDDHHMMSS).
const (
	endDateUTCTimeLayout     = "060102150405"
	endDateGeneralizedLayout = "20060102150405"
)

// utcTimeCutoverYear is the two-digit year from which a UTCTime year belongs
// to the 1900s (RFC 5280, 4.1.2.5.1).
const utcTimeCutoverYear = 50

// Digits of the two END_DATE forms.
const (
	utcTimeDigits         = 12
	generalizedTimeDigits = 14
)

// defaultNotBeforeSkew is how far before issuance a certificate becomes valid
// unless ValidityNotBefore says otherwise, to absorb clock skew.
const defaultNotBeforeSkew = 60 * time.Minute

// maxCertificateYear is the last year a GeneralizedTime can express.
const maxCertificateYear = 9999

// resolveValidity returns the point in time v denotes, counted from now.
func resolveValidity(v *Validity, now time.Time) (time.Time, error) {
	if v == nil || v.Value == nil {
		return time.Time{}, newError(errInvalidArgs, "Validity requires a Type and a Value")
	}

	value := *v.Value

	switch v.Type {
	case validityDays, validityMonths, validityYears:
		return relativeValidity(v.Type, value, now)
	case validityAbsolute:
		return time.Unix(value, 0).UTC(), nil
	case validityEndDate:
		return endDateValidity(value)
	default:
		return time.Time{}, newError(errInvalidArgs, "Unsupported validity type %q", v.Type)
	}
}

// relativeValidity returns now plus a span of days, months or years.
func relativeValidity(kind string, value int64, now time.Time) (time.Time, error) {
	if value < 1 {
		return time.Time{}, newError(errInvalidArgs, "A relative validity must be at least 1")
	}

	const maxSpan = 1000

	if value > maxSpan*365 {
		return time.Time{}, newError(errInvalidArgs, "Validity is out of range")
	}

	n := int(value)

	// Calendar arithmetic in a local zone would gain or lose an hour across a
	// daylight saving change.
	now = now.UTC().Truncate(time.Second)

	switch kind {
	case validityDays:
		return now.AddDate(0, 0, n), nil
	case validityMonths:
		return now.AddDate(0, n, 0), nil
	default:
		return now.AddDate(n, 0, 0), nil
	}
}

// endDateValidity parses an END_DATE value.
func endDateValidity(value int64) (time.Time, error) {
	digits := strconv.FormatInt(value, 10)

	var layout string

	switch len(digits) {
	case utcTimeDigits:
		layout = endDateUTCTimeLayout
	case generalizedTimeDigits:
		layout = endDateGeneralizedLayout
	default:
		return time.Time{}, newError(errInvalidArgs, "An END_DATE validity must be a UTCTime or GeneralizedTime value")
	}

	t, err := time.ParseInLocation(layout, digits, time.UTC)
	if err != nil {
		return time.Time{}, newError(errInvalidArgs, "Invalid END_DATE validity %d", value)
	}

	if layout == endDateUTCTimeLayout && t.Year() >= 2000+utcTimeCutoverYear {
		t = t.AddDate(-100, 0, 0)
	}

	return t, nil
}

// validityWindow returns the not-before and not-after times of a certificate
// requested at now.
func validityWindow(notAfter, notBefore *Validity, now time.Time) (time.Time, time.Time, error) {
	end, err := resolveValidity(notAfter, now)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}

	start := now.Add(-defaultNotBeforeSkew).UTC().Truncate(time.Second)

	if notBefore != nil {
		if notBefore.Type != validityAbsolute {
			return time.Time{}, time.Time{}, newError(errInvalidArgs, "ValidityNotBefore must use the ABSOLUTE type")
		}

		start, err = resolveValidity(notBefore, now)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
	}

	// A certificate cannot encode a later year (RFC 5280, 4.1.2.5).
	if end.Year() > maxCertificateYear || start.Year() > maxCertificateYear {
		return time.Time{}, time.Time{}, newError(errInvalidArgs, "Validity is out of range")
	}

	if !end.After(now) {
		return time.Time{}, time.Time{}, newError(errInvalidArgs, "The certificate would already have expired")
	}

	if !end.After(start) {
		return time.Time{}, time.Time{}, newError(errInvalidArgs, "The certificate validity must end after it begins")
	}

	return start, end, nil
}
