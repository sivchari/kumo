package lambda

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// The package types of a function: a zip archive, which is the default, or a
// container image.
const (
	packageTypeZip   = "Zip"
	packageTypeImage = "Image"
)

// digestSeparator precedes the digest in the URI of an image given by it.
const digestSeparator = "@sha256:"

// packageTypeOf returns the package type of a new function.
func (req *CreateFunctionRequest) packageTypeOf() string {
	return cmp.Or(req.PackageType, packageTypeZip)
}

// checkPackage refuses a new function with code or settings of the other
// package type, and an image function without an image.
// https://docs.aws.amazon.com/lambda/latest/api/API_CreateFunction.html
func (req *CreateFunctionRequest) checkPackage() error {
	packageType := req.packageTypeOf()

	switch {
	case packageType != packageTypeZip && packageType != packageTypeImage:
		return invalidSetting("1 validation error detected: Value '%s' at 'packageType' failed to satisfy "+
			"constraint: Member must satisfy enum value set: [Zip, Image]", packageType)
	case packageType == packageTypeImage && req.Code.ImageURI == "":
		return invalidSetting("Please provide ImageUri when creating a function with packageType Image.")
	}

	if err := checkCodeOfPackage(packageType, &req.Code); err != nil {
		return err
	}

	return checkSettingsOfPackage(packageType, req.Runtime, req.Handler)
}

// checkCodeOfPackage refuses the parts of code that belong to the other package
// type.
func checkCodeOfPackage(packageType string, code *FunctionCode) error {
	archive := len(code.ZipFile) > 0 || code.S3Bucket != "" || code.S3Key != "" || code.S3ObjectVersion != ""

	switch {
	case packageType == packageTypeImage && archive:
		return invalidSetting("Please don't provide ZipFile or S3Bucket for a function with packageType Image.")
	case packageType != packageTypeImage && code.ImageURI != "":
		return invalidSetting("Please don't provide ImageUri for a function with packageType Zip.")
	}

	return nil
}

// checkSettingsOfPackage refuses a Runtime or Handler for an image function,
// whose image says what to run.
func checkSettingsOfPackage(packageType, runtime, handler string) error {
	if packageType != packageTypeImage {
		return nil
	}

	for _, setting := range []struct{ name, value string }{{"Runtime", runtime}, {"Handler", handler}} {
		if setting.value != "" {
			return invalidSetting("The %s parameter is not supported for functions created with container images.",
				setting.name)
		}
	}

	return nil
}

// resolveImage returns the URI of an image by its digest, and that digest.
//
// For an image that no registry of kumo holds, the digest of an image given by
// a tag is made from the URI: it stays the same as long as the URI does.
func resolveImage(uri string) (string, string) {
	if repository, digest, ok := strings.Cut(uri, digestSeparator); ok {
		return repository + digestSeparator + digest, digest
	}

	repository := uri
	// A colon before the last slash is that of a registry port.
	if i := strings.LastIndex(uri, ":"); i > strings.LastIndex(uri, "/") {
		repository = uri[:i]
	}

	sum := sha256.Sum256([]byte(uri))
	digest := hex.EncodeToString(sum[:])

	return repository + digestSeparator + digest, digest
}

// location returns the Code of GetFunction for fn: its image, or where to
// download its archive from.
func (fn *Function) location(download string) *FunctionCodeLocation {
	if fn.PackageType == packageTypeImage {
		location := &FunctionCodeLocation{RepositoryType: "ECR"}

		if fn.Code != nil && fn.Code.ImageURI != "" {
			location.ImageURI = fn.Code.ImageURI
			location.ResolvedImageURI, _ = resolveImage(fn.Code.ImageURI)

			if fn.Code.ImageDigest != "" {
				repository, _, _ := strings.Cut(location.ResolvedImageURI, digestSeparator)
				location.ResolvedImageURI = repository + digestSeparator + fn.Code.ImageDigest
			}
		}

		return location
	}

	location := &FunctionCodeLocation{RepositoryType: "S3", Location: download}
	if fn.Code != nil {
		location.SourceKMSKeyArn = fn.Code.SourceKMSKeyArn
	}

	return location
}
