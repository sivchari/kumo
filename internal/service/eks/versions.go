package eks

// supportedVersions are the Kubernetes versions Amazon EKS supports, in
// standard or extended support.
// https://docs.aws.amazon.com/eks/latest/userguide/kubernetes-versions.html
var supportedVersions = []string{"1.32", "1.33", "1.34", "1.35", "1.36", "1.37"}

// defaultKubernetesVersion is the version of a cluster that names none. AWS
// says it might not be the latest one and does not name it, so it is the one
// before the latest.
const defaultKubernetesVersion = "1.36"
