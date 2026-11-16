package gui

// runMove moves a message (and its thread) into a topic: of channelID, or
// of a new channel named name. It waits for the server's MoveToTopic (the
// API agent's, 2026-11-16) and says so meanwhile.
func (thisRef *GUI) runMove(messageID, channelID, name, title string) {
	thisRef.toast("Moving to a topic comes with the server's MoveToTopic call, not here yet.")
}
