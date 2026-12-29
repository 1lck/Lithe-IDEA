package aiwindow

// uncached is the tokens of the prompt that were not read from or written to the cache, and the
// output: what the page counts when the user asks for the tokens without the cache's.
func (t tokenSums) uncached() uint64 { return t.input + t.output }
