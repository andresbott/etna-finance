package finance

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
)

// CategoryHandler serves the categories together with their patterns, which another store holds in the same database.
type CategoryHandler struct {
	DB       *gorm.DB
	Store    *accounting.Store
	Patterns *csvimport.Store
}

// inTx runs fn with both stores bound to one transaction. Inside fn, use only these stores.
func (h *CategoryHandler) inTx(ctx context.Context, fn func(ctx context.Context, fin *accounting.Store, patterns *csvimport.Store) error) error {
	return h.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		patterns := h.Patterns.WithTx(tx)
		// This deletes nothing, but it takes the write lock. The accounting store reads first when it binds to tx, and in
		// SQLite a transaction that starts with a read cannot write after another connection has committed.
		if err := patterns.DeleteCategoryPatterns(ctx, nil); err != nil {
			return err
		}
		fin, err := h.Store.WithTx(tx, nil) // the categories need no market data
		if err != nil {
			return err
		}
		return fn(ctx, fin, patterns)
	})
}

// Category types.
const (
	IncomeCategoryType  = "income"
	ExpenseCategoryType = "expense"
)

// Common category payloads.
type categoryPayload struct {
	ID          uint             `json:"id"`
	ParentID    uint             `json:"parentId,omitempty"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Icon        string           `json:"icon"`
	Patterns    []patternPayload `json:"patterns"`
}

type patternPayload struct {
	Pattern string `json:"pattern"`
	IsRegex bool   `json:"isRegex"`
}

func patternsFromPayload(in []patternPayload) []csvimport.CategoryPattern {
	out := make([]csvimport.CategoryPattern, len(in))
	for i, p := range in {
		out[i] = csvimport.CategoryPattern(p)
	}
	return out
}

// patternsToPayload returns an empty list for no patterns, so that the JSON has no null.
func patternsToPayload(in []csvimport.CategoryPattern) []patternPayload {
	out := make([]patternPayload, len(in))
	for i, p := range in {
		out[i] = patternPayload(p)
	}
	return out
}

// isPatternError reports whether a pattern of the user is invalid. It gets its own status, 422, so that the UI can show
// the patterns.
func isPatternError(err error) bool {
	var target csvimport.ValidationError
	return errors.As(err, &target)
}

type categoryUpdatePayload struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Icon        string            `json:"icon"`
	ParentID    *uint             `json:"parentId,omitempty"`
	Patterns    *[]patternPayload `json:"patterns,omitempty"` // nil keeps the patterns
}

type categoryMovePayload struct {
	TargetParentID uint `json:"targetParentId"`
}

func (h *CategoryHandler) CreateIncome() http.Handler {
	return h.createCategory(IncomeCategoryType)
}

func (h *CategoryHandler) CreateExpense() http.Handler {
	return h.createCategory(ExpenseCategoryType)
}

func (h *CategoryHandler) createCategory(categoryType string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil {
			http.Error(w, "request had empty body", http.StatusBadRequest)
			return
		}

		if categoryType != IncomeCategoryType && categoryType != ExpenseCategoryType {
			http.Error(w, "invalid category type: "+categoryType, http.StatusBadRequest)
			return
		}

		payload := categoryPayload{}
		err := json.NewDecoder(r.Body).Decode(&payload)
		if err != nil {
			http.Error(w, "unable to decode json: "+err.Error(), http.StatusBadRequest)
			return
		}
		if payload.Name == "" {
			http.Error(w, "wrong payload: Name is empty", http.StatusBadRequest)
			return
		}

		data := accounting.CategoryData{
			Name:        payload.Name,
			Description: payload.Description,
			Icon:        payload.Icon,
			Type:        storedCategoryType(categoryType),
		}
		stored := patternsFromPayload(payload.Patterns)
		catID, err := h.storeCategory(r.Context(), data, payload.ParentID, stored)
		if err != nil {
			switch {
			case isPatternError(err):
				http.Error(w, err.Error(), http.StatusUnprocessableEntity)
				return
			case isValidationError(err):
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			case errors.Is(err, accounting.ErrCategoryNotFound):
				http.Error(w, "unable to store data in DB: "+err.Error(), http.StatusNotFound)
				return
			case errors.Is(err, accounting.ErrCategoryConstraintViolation):
				http.Error(w, "unable to store data in DB: "+err.Error(), http.StatusConflict)
				return
			default:
				http.Error(w, "unable to store data in DB: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
		category := categoryPayload{
			ID:          catID,
			ParentID:    payload.ParentID,
			Name:        data.Name,
			Description: data.Description,
			Icon:        data.Icon,
			Patterns:    patternsToPayload(stored),
		}

		var respJSON []byte
		respJSON, err = json.Marshal(category)
		if err != nil {
			http.Error(w, "response marshal error: "+err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)
	})
}

// storedCategoryType returns the type of the store for one of the two category types of the API.
func storedCategoryType(categoryType string) accounting.CategoryType {
	if categoryType == IncomeCategoryType {
		return accounting.IncomeCategory
	}
	return accounting.ExpenseCategory
}

// storeCategory creates a category with its patterns, or nothing at all.
func (h *CategoryHandler) storeCategory(ctx context.Context, data accounting.CategoryData, parent uint, items []csvimport.CategoryPattern) (id uint, err error) {
	err = h.inTx(ctx, func(ctx context.Context, fin *accounting.Store, patterns *csvimport.Store) error {
		id, err = fin.CreateCategory(ctx, data, parent)
		if err != nil {
			return err
		}
		return patterns.SetCategoryPatterns(ctx, id, items)
	})
	return id, err
}

func (h *CategoryHandler) UpdateIncome(id uint) http.Handler {
	return h.updateCategory(id, IncomeCategoryType)
}

func (h *CategoryHandler) UpdateExpense(id uint) http.Handler {
	return h.updateCategory(id, ExpenseCategoryType)
}

func (h *CategoryHandler) updateCategory(id uint, categoryType string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil {
			http.Error(w, "request had empty body", http.StatusBadRequest)
			return
		}

		if categoryType != IncomeCategoryType && categoryType != ExpenseCategoryType {
			http.Error(w, "invalid category type: "+categoryType, http.StatusBadRequest)
			return
		}

		payload := categoryUpdatePayload{}
		err := json.NewDecoder(r.Body).Decode(&payload)
		if err != nil {
			http.Error(w, "unable to decode json: "+err.Error(), http.StatusBadRequest)
			return
		}

		err = h.inTx(r.Context(), func(ctx context.Context, fin *accounting.Store, patterns *csvimport.Store) error {
			if err := updateCategory(ctx, id, categoryType, payload, fin); err != nil {
				return err
			}
			if payload.Patterns == nil {
				return nil
			}
			return patterns.SetCategoryPatterns(ctx, id, patternsFromPayload(*payload.Patterns))
		})
		if err != nil {
			switch {
			case isPatternError(err):
				http.Error(w, err.Error(), http.StatusUnprocessableEntity)
				return
			case isValidationError(err):
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			case errors.Is(err, accounting.ErrCategoryNotFound):
				http.Error(w, "unable to update category in DB: "+err.Error(), http.StatusNotFound)
				return
			case errors.Is(err, accounting.ErrCategoryConstraintViolation):
				http.Error(w, "unable to update category in DB: "+err.Error(), http.StatusConflict)
				return
			default:
				http.Error(w, "unable to update category in DB: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	})
}

// updateCategory is an internal function taking care of running the update operations and returning an error if anything goes wrong.
func updateCategory(ctx context.Context, id uint, categoryType string, payload categoryUpdatePayload, store *accounting.Store) error {
	var err error

	data := accounting.CategoryData{
		Name:        payload.Name,
		Description: payload.Description,
		Icon:        payload.Icon,
		Type:        storedCategoryType(categoryType),
	}

	err = store.UpdateCategory(ctx, id, data)
	if err != nil {
		return err
	}

	if payload.ParentID != nil {
		err = store.MoveCategory(ctx, id, *payload.ParentID)
		if err != nil {
			return err
		}
	}
	return nil
}

func (h *CategoryHandler) MoveIncome(id uint) http.Handler {
	return h.moveCategory(id, IncomeCategoryType)
}

func (h *CategoryHandler) MoveExpense(id uint) http.Handler {
	return h.moveCategory(id, ExpenseCategoryType)
}

func (h *CategoryHandler) moveCategory(id uint, categoryType string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil {
			http.Error(w, "request had empty body", http.StatusBadRequest)
			return
		}

		if categoryType != IncomeCategoryType && categoryType != ExpenseCategoryType {
			http.Error(w, "invalid category type: "+categoryType, http.StatusBadRequest)
			return
		}

		payload := categoryMovePayload{}
		err := json.NewDecoder(r.Body).Decode(&payload)
		if err != nil {
			http.Error(w, "unable to decode json: "+err.Error(), http.StatusBadRequest)
			return
		}

		err = h.Store.MoveCategory(r.Context(), id, payload.TargetParentID)
		if err != nil {
			switch {
			case isValidationError(err):
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			case errors.Is(err, accounting.ErrCategoryNotFound):
				http.Error(w, "unable to move category in DB: "+err.Error(), http.StatusNotFound)
				return
			default:
				http.Error(w, "unable to move category in DB: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	})
}

func (h *CategoryHandler) DeleteIncome(id uint) http.Handler {
	return h.deleteRecurseCategory(id, IncomeCategoryType)
}

func (h *CategoryHandler) DeleteExpense(id uint) http.Handler {
	return h.deleteRecurseCategory(id, ExpenseCategoryType)
}

func (h *CategoryHandler) deleteRecurseCategory(id uint, categoryType string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if categoryType != IncomeCategoryType && categoryType != ExpenseCategoryType {
			http.Error(w, "invalid category type: "+categoryType, http.StatusBadRequest)
			return
		}

		err := h.deleteCategoryTree(r.Context(), id, storedCategoryType(categoryType))
		if err != nil {
			switch {
			case errors.Is(err, accounting.ErrCategoryNotFound):
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			case errors.Is(err, accounting.ErrCategoryConstraintViolation):
				http.Error(w, "unable to delete category: "+err.Error(), http.StatusConflict)
				return
			default:
				http.Error(w, "unable to delete category: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	})
}

// deleteCategoryTree deletes a category of the given type and its descendants, all with their patterns, or nothing at all.
func (h *CategoryHandler) deleteCategoryTree(ctx context.Context, id uint, categoryType accounting.CategoryType) error {
	return h.inTx(ctx, func(ctx context.Context, fin *accounting.Store, patterns *csvimport.Store) error {
		category, err := fin.GetCategory(ctx, id)
		if err != nil {
			return err
		}
		if category.Type != categoryType {
			return accounting.ErrCategoryConstraintViolation
		}
		children, err := fin.ListDescendantCategories(ctx, id, -1, categoryType)
		if err != nil {
			return err
		}
		if err := fin.DeleteCategoryRecursive(ctx, id); err != nil {
			return err
		}
		ids := []uint{id}
		for _, child := range children {
			ids = append(ids, child.ID)
		}
		return patterns.DeleteCategoryPatterns(ctx, ids)
	})
}

func (h *CategoryHandler) ListIncome(id uint) http.Handler {
	return h.listCategory(id, IncomeCategoryType)
}

func (h *CategoryHandler) ListExpense(id uint) http.Handler {
	return h.listCategory(id, ExpenseCategoryType)
}

// listCategory lists all categories of type categoryType for the given parent id.
func (h *CategoryHandler) listCategory(id uint, categoryType string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		type payload struct {
			Items []categoryPayload `json:"items"`
		}

		var category accounting.CategoryType
		switch categoryType {
		case IncomeCategoryType:
			category = accounting.IncomeCategory
		case ExpenseCategoryType:
			category = accounting.ExpenseCategory
		default:
			http.Error(w, "invalid category type: "+categoryType, http.StatusBadRequest)
			return
		}

		// Without this error the categories would look like they have no patterns, and the next save would delete them.
		patterns, err := h.Patterns.ListCategoryPatterns(r.Context())
		if err != nil {
			http.Error(w, "unable to list category patterns: "+err.Error(), http.StatusInternalServerError)
			return
		}

		items, err := h.Store.ListDescendantCategories(r.Context(), id, -1, category)
		if err != nil {
			http.Error(w, "unable to list categories: "+err.Error(), http.StatusInternalServerError)
			return
		}
		outItems := make([]categoryPayload, len(items))
		for i, item := range items {
			outItems[i] = categoryPayload{
				ID:          item.ID,
				Name:        item.Name,
				Description: item.Description,
				Icon:        item.Icon,
				ParentID:    item.ParentID,
				Patterns:    patternsToPayload(patterns[item.ID]),
			}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(payload{Items: outItems}); err != nil {
			http.Error(w, "Error encoding JSON: "+err.Error(), http.StatusInternalServerError)
		}
	})
}
