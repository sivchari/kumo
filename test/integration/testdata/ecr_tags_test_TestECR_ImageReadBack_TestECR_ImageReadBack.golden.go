{
  "failures": [
    "missing  ImageNotFound",
    "missing sha256:885fe65f4048a03d7543f512aad933510a9645d3c3aff8caa35447007e26807c ImageNotFound",
    "given sha256:885fe65f4048a03d7543f512aad933510a9645d3c3aff8caa35447007e26807c ImageTagDoesNotMatchDigest",
    " sha256:xyz InvalidImageDigest",
    "  MissingDigestAndTag"
  ],
  "got": [
    {
      "ImageId": {
        "ImageDigest": "sha256:885fe65f4048a03d7543f512aad933510a9645d3c3aff8caa35447007e26807c",
        "ImageTag": "v1"
      },
      "ImageManifest": "{\"schemaVersion\":2,\"mediaType\":\"application/vnd.docker.distribution.manifest.v2+json\",\"config\":{\"mediaType\":\"application/vnd.docker.container.image.v1+json\",\"size\":1000,\"digest\":\"sha256:1111111111111111111111111111111111111111111111111111111111111111\"},\"layers\":[{\"mediaType\":\"application/vnd.docker.image.rootfs.diff.tar.gzip\",\"size\":2000,\"digest\":\"sha256:2222222222222222222222222222222222222222222222222222222222222222\"},{\"mediaType\":\"application/vnd.docker.image.rootfs.diff.tar.gzip\",\"size\":3000,\"digest\":\"sha256:3333333333333333333333333333333333333333333333333333333333333333\"}]}",
      "ImageManifestMediaType": "application/vnd.docker.distribution.manifest.v2+json",
      "RegistryId": "000000000000",
      "RepositoryName": "test-ecr-read-back"
    },
    {
      "ImageId": {
        "ImageDigest": "sha256:bafebd36189ad3688b7b3915ea55d461e0bfcfbdde11e54b0a123999fb6be50f",
        "ImageTag": null
      },
      "ImageManifest": "{\"schemaVersion\":2}",
      "ImageManifestMediaType": "application/vnd.oci.image.manifest.v1+json",
      "RegistryId": "000000000000",
      "RepositoryName": "test-ecr-read-back"
    }
  ],
  "put again without one": {
    "ImageId": {
      "ImageDigest": "sha256:bafebd36189ad3688b7b3915ea55d461e0bfcfbdde11e54b0a123999fb6be50f",
      "ImageTag": "again"
    },
    "ImageManifest": "{\"schemaVersion\":2}",
    "ImageManifestMediaType": "application/vnd.oci.image.manifest.v1+json",
    "RegistryId": "000000000000",
    "RepositoryName": "test-ecr-read-back"
  },
  "put with a given type": {
    "ImageId": {
      "ImageDigest": "sha256:bafebd36189ad3688b7b3915ea55d461e0bfcfbdde11e54b0a123999fb6be50f",
      "ImageTag": "given"
    },
    "ImageManifest": "{\"schemaVersion\":2}",
    "ImageManifestMediaType": "application/vnd.oci.image.manifest.v1+json",
    "RegistryId": "000000000000",
    "RepositoryName": "test-ecr-read-back"
  },
  "put with its own type": {
    "ImageId": {
      "ImageDigest": "sha256:885fe65f4048a03d7543f512aad933510a9645d3c3aff8caa35447007e26807c",
      "ImageTag": "v1"
    },
    "ImageManifest": "{\"schemaVersion\":2,\"mediaType\":\"application/vnd.docker.distribution.manifest.v2+json\",\"config\":{\"mediaType\":\"application/vnd.docker.container.image.v1+json\",\"size\":1000,\"digest\":\"sha256:1111111111111111111111111111111111111111111111111111111111111111\"},\"layers\":[{\"mediaType\":\"application/vnd.docker.image.rootfs.diff.tar.gzip\",\"size\":2000,\"digest\":\"sha256:2222222222222222222222222222222222222222222222222222222222222222\"},{\"mediaType\":\"application/vnd.docker.image.rootfs.diff.tar.gzip\",\"size\":3000,\"digest\":\"sha256:3333333333333333333333333333333333333333333333333333333333333333\"}]}",
    "ImageManifestMediaType": "application/vnd.docker.distribution.manifest.v2+json",
    "RegistryId": "000000000000",
    "RepositoryName": "test-ecr-read-back"
  }
}