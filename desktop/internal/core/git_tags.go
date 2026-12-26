package core

import (
	"context"
	"fmt"
)

// GitTag is one tag returned by git.tags, carrying the tag object's identity,
// peeled target commit ID, optional subject line (annotation subject for
// annotated tags, or the target commit subject for lightweight tags), creator
// date (ISO-8601), and whether it is an annotated tag object rather than a
// lightweight tag.
type GitTag struct {
	Name        string  `json:"name"`
	ObjectID    string  `json:"objectId"`
	TargetID    string  `json:"targetId"`
	Message     *string `json:"message"`
	Date        string  `json:"date"`
	IsAnnotated bool    `json:"isAnnotated"`
}

func decodeGitTags(tags *[]GitTag) ([]GitTag, error) {
	const command = "git.tags"
	if tags == nil {
		return nil, newParseError(command, "git.tags returned no tag list", "")
	}
	for i := range *tags {
		tag := (*tags)[i]
		if tag.Name == "" || tag.ObjectID == "" || tag.TargetID == "" {
			return nil, newParseError(command, fmt.Sprintf("git.tags returned invalid tag entry %d", i), "")
		}
	}
	return nonNil(*tags), nil
}

// GitTags returns the tags of the repository at root, including tag object ID,
// peeled target commit ID, optional subject line (annotation subject for
// annotated tags, or the target commit subject for lightweight tags), creator
// date, and whether each tag is annotated.
//
// GitTags starts git and blocks; call it from a background goroutine.
func (c *Client) GitTags(ctx context.Context, root string) ([]GitTag, error) {
	var response struct {
		Tags *[]GitTag `json:"tags"`
	}
	if err := c.Execute(ctx, "git.tags", gitRootRequest{Root: root}, &response); err != nil {
		return nil, err
	}
	return decodeGitTags(response.Tags)
}

// GitCreateTag creates the tag name at revision in the repository at root. An empty message
// makes a lightweight tag; a non-empty one makes an annotated tag with that message. Core
// refuses a duplicate name or a revision that is not a commit with an invalid_request error.
//
// GitCreateTag starts git and blocks; call it from a background goroutine.
func (c *Client) GitCreateTag(ctx context.Context, root, name, revision, message string) error {
	return c.gitWrite(ctx, gitWriteRequest{
		Root:        root,
		Operation:   "createTag",
		Name:        name,
		Revision:    revision,
		Message:     message,
		Lightweight: message == "",
	})
}

// GitDeleteTag removes the tag name from the repository at root.
//
// GitDeleteTag starts git and blocks; call it from a background goroutine.
func (c *Client) GitDeleteTag(ctx context.Context, root, name string) error {
	return c.gitWrite(ctx, gitWriteRequest{Root: root, Operation: "deleteTag", Name: name})
}
