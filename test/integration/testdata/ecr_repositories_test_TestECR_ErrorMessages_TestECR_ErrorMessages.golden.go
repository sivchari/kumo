{
  "create again": "RepositoryAlreadyExistsException 400: The repository with name 'test-ecr-messages' already exists in the registry with id '000000000000'",
  "delete with images": "RepositoryNotEmptyException 400: The repository with name 'test-ecr-messages' in registry with id '000000000000' cannot be deleted because it still contains images",
  "push": "ok",
  "push again": "ImageAlreadyExistsException 400: Image with digest 'sha256:2bfd14f43d17fc7cea24e0917a8879b4b2f880b8baeec1b9d90fbaad655e71bd' and tag 'v1' already exists in the repository with name 'test-ecr-messages' in registry with id '000000000000'",
  "push again without a tag": "ImageAlreadyExistsException 400: Image with digest 'sha256:2bfd14f43d17fc7cea24e0917a8879b4b2f880b8baeec1b9d90fbaad655e71bd' already exists in the repository with name 'test-ecr-messages' in registry with id '000000000000'",
  "push to an immutable tag": "ImageTagAlreadyExistsException 400: The image tag 'v1' already exists in the 'test-ecr-messages' repository and cannot be overwritten because the tag is immutable.",
  "unknown image": "ImageNotFound: Requested image not found",
  "unknown repository": "RepositoryNotFoundException 400: The repository with name 'test-ecr-messages-absent' does not exist in the registry with id '000000000000'"
}