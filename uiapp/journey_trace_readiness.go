package uiapp

// JourneyTraceKey separates controls that have the same name in successive listings.
func JourneyTraceKey(name, displayedPath, listingKey string) [3]string {
	return [3]string{name, displayedPath, listingKey}
}
