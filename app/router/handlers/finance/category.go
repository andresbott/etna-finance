package finance

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/andresbott/etna/internal/accounting"
)

type CategoryHandler struct {
	Store *accounting.Store
}

// Category types.
const (
	IncomeCategoryType  = "income"
	ExpenseCategoryType = "expense"
)

// Using validationErr from account.go

// Common category payloads.
type categoryPayload struct {
	ID          uint   `json:"id"`
	ParentID    uint   `json:"parentId,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
}

type categoryUpdatePayload struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	ParentID    *uint  `json:"parentId,omitempty"`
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

		var catID uint
		data := accounting.CategoryData{
			Name:        payload.Name,
			Description: payload.Description,
			Icon:        payload.Icon,
		}
		switch categoryType {
		case IncomeCategoryType:
			data.Type = accounting.IncomeCategory
		case ExpenseCategoryType:
			data.Type = accounting.ExpenseCategory
		}

		catID, err = h.Store.CreateCategory(r.Context(), data, payload.ParentID)
		if err != nil {
			if errors.As(err, &validationErr) {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			} else {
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

		err = updateCategory(r.Context(), id, categoryType, payload, h.Store)
		if err != nil {
			if errors.As(err, &validationErr) {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			} else if errors.Is(err, accounting.ErrCategoryNotFound) {
				http.Error(w, "unable to update category in DB: "+err.Error(), http.StatusNotFound)
				return
			} else {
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
	}

	switch categoryType {
	case IncomeCategoryType:
		data.Type = accounting.IncomeCategory
	case ExpenseCategoryType:
		data.Type = accounting.ExpenseCategory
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
			if errors.As(err, &validationErr) {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			} else if errors.Is(err, accounting.ErrCategoryNotFound) {
				http.Error(w, "unable to move category in DB: "+err.Error(), http.StatusNotFound)
				return
			} else {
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

		err := h.Store.DeleteCategoryRecursive(r.Context(), id)
		if err != nil {
			if errors.Is(err, accounting.ErrCategoryNotFound) {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			} else if errors.Is(err, accounting.ErrCategoryConstraintViolation) {
				http.Error(w, "unable to delete category: "+err.Error(), http.StatusConflict)
				return
			} else {
				http.Error(w, "unable to delete category: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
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
		depth := 4 // TODO expose as parameter

		type payload struct {
			Items []categoryPayload `json:"items"`
		}

		var (
			outItems []categoryPayload
			err      error
		)

		switch categoryType {
		case IncomeCategoryType:

			items, err := h.Store.ListDescendantCategories(r.Context(), id, depth, accounting.IncomeCategory)
			if err != nil {
				break
			}
			outItems = make([]categoryPayload, len(items))
			for i, item := range items {
				outItems[i] = categoryPayload{
					ID:          item.ID,
					Name:        item.Name,
					Description: item.Description,
					Icon:        item.Icon,
					ParentID:    item.ParentID,
				}
			}

		case ExpenseCategoryType:

			items, err := h.Store.ListDescendantCategories(r.Context(), id, depth, accounting.ExpenseCategory)
			if err != nil {
				break
			}
			outItems = make([]categoryPayload, len(items))
			for i, item := range items {
				outItems[i] = categoryPayload{
					ID:          item.ID,
					Name:        item.Name,
					Description: item.Description,
					Icon:        item.Icon,
					ParentID:    item.ParentID,
				}
			}

		default:
			http.Error(w, "invalid category type: "+categoryType, http.StatusBadRequest)
			return
		}

		if err != nil {
			if errors.Is(err, accounting.ErrCategoryNotFound) {
				http.Error(w, err.Error(), http.StatusNotFound)
			} else {
				http.Error(w, "unable to delete category: "+err.Error(), http.StatusInternalServerError)
			}
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(payload{Items: outItems}); err != nil {
			http.Error(w, "Error encoding JSON: "+err.Error(), http.StatusInternalServerError)
		}
	})
}
