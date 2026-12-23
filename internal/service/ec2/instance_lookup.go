package ec2

// checkInstancesExistLocked fails unless every ID names an instance. A
// malformed ID is reported ahead of a missing instance, and only an ID that
// names none is judged by its shape. The caller must hold the lock.
func (m *MemoryStorage) checkInstancesExistLocked(ids []string) error {
	var missing error

	for _, id := range ids {
		if _, ok := m.Instances[id]; ok {
			continue
		}

		if err := checkInstanceID(id); err != nil {
			return err
		}

		if missing == nil {
			missing = instanceNotFound(id)
		}
	}

	return missing
}
