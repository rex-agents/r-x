package transcript

import "github.com/charmbracelet/x/ansi"

// reviewsBlock is the terminal's Reviews (the review queue, docs/rux/review.md): what it is and
// where to work it. The queue itself is live and the owner's (notes, their screenshots, sending
// them to the agent, reviewer links), which the app does and a transcript can't, so this says
// what's there and where to go rather than drawing a stale copy.
func reviewsBlock(thread, review string, w int) []string {
	whose := "this thread"
	if thread != "" {
		whose = "thread " + thread
	}
	if review != "" {
		whose += " · " + review
	}
	out := []string{StAccent.Render("◎ ") + StBold.Render("Review queue") + StFaint.Render(ansi.Truncate(" · "+whose, max(w-14, 1), "…"))}
	out = append(out, wrapStyled(StText, "Reviewers' notes on the agent's app wait here. Nothing reaches the agent until you send it.", w)...)
	return append(out, wrapStyled(StFaint, "Open this conversation in the rux web app to see the notes and their screenshots, send the ones that matter to the agent with your own words, dismiss the rest, make a reviewer link or stop the review.", w)...)
}
