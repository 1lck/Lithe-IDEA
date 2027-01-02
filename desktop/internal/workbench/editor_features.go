package workbench

// editorFeatures is the state of the editor's own features beyond the language popups. Each
// feature keeps its state in its own file's type; the App holds them here as one field so a
// new feature adds no field to the shared App.
type editorFeatures struct {
	nav navigationHistoryState
	// requests counts the editor's own language requests, which name them (editor_requests.go).
	requests         uint64
	outline          outlineState
	copyReference    copyReferenceState
	defaultFolds     defaultFoldsState
	refs             referencesState
	encoding         encodingState
	lsp              lspLogState
	tokens           semanticTokensState
	colorDecorations colorDecorationsState
	lineDecorations  lineDecorationsState
	docComments      docCommentsState
}
