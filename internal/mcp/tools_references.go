package mcp

import (
	"context"
	"errors"
	"fmt"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

type referenceKindInput struct {
	Kind string `json:"kind" jsonschema:"One of: brand, platform, broker, category, tag"`
}

type referenceListOutput struct {
	References []referenceDTO `json:"references"`
}

type referenceCreateInput struct {
	Kind  string `json:"kind" jsonschema:"One of: brand, platform, broker, category, tag"`
	Name  string `json:"name" jsonschema:"Display name (unique per kind, case-insensitive)"`
	Color string `json:"color,omitempty" jsonschema:"Optional hex color (categories/tags), e.g. #4F46E5"`
}

type referenceUpdateInput struct {
	ID    string `json:"id" jsonschema:"The reference id (UUID) to update"`
	Name  string `json:"name" jsonschema:"New display name"`
	Color string `json:"color,omitempty" jsonschema:"New hex color"`
}

type referenceIDInput struct {
	ID string `json:"id" jsonschema:"The reference id (UUID)"`
}

type referenceOutput struct {
	Reference referenceDTO `json:"reference"`
}

func toolReferenceList(ctx context.Context, _ *mcpsdk.CallToolRequest, in referenceKindInput) (*mcpsdk.CallToolResult, referenceListOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, referenceListOutput{}, errUnauthenticated
	}
	if !purchases.IsValidKind(in.Kind) {
		return nil, referenceListOutput{}, fmt.Errorf("invalid kind %q", in.Kind)
	}
	refs, err := purchases.R().ListReferences(user.ID, in.Kind)
	if err != nil {
		return nil, referenceListOutput{}, err
	}
	return nil, referenceListOutput{References: toReferenceDTOs(refs)}, nil
}

func toolReferenceCreate(ctx context.Context, _ *mcpsdk.CallToolRequest, in referenceCreateInput) (*mcpsdk.CallToolResult, referenceOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, referenceOutput{}, errUnauthenticated
	}
	ref := purchases.Reference{Kind: in.Kind, Name: in.Name, Color: in.Color}
	if ok, err := ref.IsValid(); !ok {
		return nil, referenceOutput{}, err
	}
	id, err := purchases.R().CreateReference(user.ID, ref)
	if err != nil {
		if utils.UniqueViolation(err) != nil {
			return nil, referenceOutput{}, fmt.Errorf("a %s named %q already exists", in.Kind, in.Name)
		}
		return nil, referenceOutput{}, err
	}
	ref.ID = id
	ref.UserID = user.ID
	return nil, referenceOutput{Reference: toReferenceDTO(ref)}, nil
}

func toolReferenceUpdate(ctx context.Context, _ *mcpsdk.CallToolRequest, in referenceUpdateInput) (*mcpsdk.CallToolResult, referenceOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, referenceOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, referenceOutput{}, fmt.Errorf("invalid id %q", in.ID)
	}
	ref := purchases.Reference{ID: id, Name: in.Name, Color: in.Color}
	if ref.Name == "" {
		return nil, referenceOutput{}, purchases.ErrReferenceNameRequired
	}
	if err := purchases.R().UpdateReference(user.ID, ref); err != nil {
		switch {
		case errors.Is(err, purchases.ErrReferenceNotFound):
			return nil, referenceOutput{}, errors.New("reference not found")
		case utils.UniqueViolation(err) != nil:
			return nil, referenceOutput{}, fmt.Errorf("a reference named %q already exists", in.Name)
		default:
			return nil, referenceOutput{}, err
		}
	}
	ref.UserID = user.ID
	return nil, referenceOutput{Reference: toReferenceDTO(ref)}, nil
}

func toolReferenceDelete(ctx context.Context, _ *mcpsdk.CallToolRequest, in referenceIDInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, deleteOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, deleteOutput{}, fmt.Errorf("invalid id %q", in.ID)
	}
	if err := purchases.R().DeleteReference(user.ID, id); err != nil {
		if errors.Is(err, purchases.ErrReferenceNotFound) {
			return nil, deleteOutput{}, errors.New("reference not found")
		}
		return nil, deleteOutput{}, err
	}
	return nil, deleteOutput{Deleted: true}, nil
}
