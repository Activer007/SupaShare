package notifystate

// UpdateSettings changes the instance switches. Disabling notifications
// cancels all work that has not yet been handed to SMTP.
func UpdateSettings(s *State, enabled, showRequestName bool, by int, now int64) bool {
	if s.Settings.Enabled == enabled && s.Settings.ShowRequestName == showRequestName {
		return false
	}
	if !enabled {
		cancelWork(s, func(string, int) bool { return true })
	}
	s.Settings.Enabled, s.Settings.ShowRequestName = enabled, showRequestName
	s.Settings.UpdatedBy, s.Settings.UpdatedAt = by, now
	return true
}

// ReserveTest admits one administrator test mail within the instance limits.
func ReserveTest(s *State, now int64) error {
	sends := recent(s.TestSends, now, hour)
	if len(sends) >= TestHourly || (len(sends) > 0 && now-sends[len(sends)-1] < TestInterval) {
		return ErrRateLimited
	}
	s.TestSends = append(sends, now)
	return nil
}

// RecipientFailure reports categories caused by the recipient address itself
// rather than by the server or connection.
func RecipientFailure(category string) bool {
	return category == "recipient-rejected" || category == "recipient-invalid"
}

// RecordDelivery stores the non-secret outcome of an SMTP transaction. A
// successful delivery marks the current configuration fingerprint verified.
// A test result is always recorded; a failure caused by the recipient address
// does not mark the server as failing.
func RecordDelivery(s *State, fingerprint string, ok bool, category string, test bool, now int64) {
	if !validCategory(category) {
		category = "error"
	}
	if test {
		s.Settings.LastTestAt, s.Settings.LastTestOK = now, ok
	}
	if !ok && RecipientFailure(category) {
		return
	}
	if ok {
		s.Settings.LastSuccessAt = now
		if len(fingerprint) <= 64 {
			s.Settings.VerifiedFingerprint = fingerprint
		}
		return
	}
	s.Settings.LastFailureAt, s.Settings.LastFailureCategory = now, category
}
