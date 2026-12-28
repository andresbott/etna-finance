package accounting

import (
	"context"
	"errors"
	"fmt"

	closuretree "github.com/go-bumbu/closure-tree"
)

// sharedTenant is used for all category operations so there is a single global tree.
// We use the closure-tree DefaultTenant so that Add (which applies defaultTenant) and
// Descendants (which does not) query the same stored tenant.
const sharedTenant = closuretree.DefaultTenant

// Define error variables to match with model errors.
var (
	ErrCategoryNotFound            = errors.New("category not found")
	ErrCategoryConstraintViolation = errors.New("category type constraint violation")
	ErrWrongCategoryType           = errors.New("wrong category type")
)

func handleErr(err error) error {
	if err != nil {
		if errors.Is(err, closuretree.ErrNodeNotFound) {
			return ErrCategoryNotFound
		}
		return err
	}
	return nil
}

type CategoryType int8

const (
	UndefinedCategory CategoryType = iota
	IncomeCategory
	ExpenseCategory
)

// dbCategory holds the needed information of a tag with a tree structure.
type dbCategory struct {
	closuretree.Node
	Name        string
	Description string
	Icon        string
	Type        CategoryType  `gorm:"<-:create"`
	Children    []*dbCategory `gorm:"-"`
}

type CategoryData struct {
	Name        string
	Description string
	Icon        string
	Type        CategoryType
}

func (store *Store) CreateCategory(ctx context.Context, cat CategoryData, parent uint) (uint, error) {
	if cat.Type != IncomeCategory && cat.Type != ExpenseCategory {
		return 0, ErrWrongCategoryType
	}
	if cat.Name == "" {
		return 0, errors.New("name cannot be empty")
	}
	return store.RestoreCategory(ctx, cat, parent)
}

// RestoreCategory stores a category of a backup as it was. The name can be empty, as an update allows that.
func (store *Store) RestoreCategory(ctx context.Context, cat CategoryData, parent uint) (uint, error) {
	var err error

	if cat.Type != IncomeCategory && cat.Type != ExpenseCategory {
		return 0, ErrWrongCategoryType
	}

	if parent != 0 {
		parentNode := dbCategory{}
		err = store.categoryTree.GetNode(ctx, parent, sharedTenant, &parentNode)
		if err != nil {
			return 0, fmt.Errorf("unable to get parent category: %w", handleErr(err))
		}
		if parentNode.Type != cat.Type {
			return 0, ErrCategoryConstraintViolation
		}
	}

	payload := dbCategory{
		Node:        closuretree.Node{},
		Name:        cat.Name,
		Description: cat.Description,
		Icon:        cat.Icon,
		Type:        cat.Type,
	}
	err = store.categoryTree.Add(ctx, &payload, parent, sharedTenant)
	if err != nil {
		return 0, handleErr(err)
	}
	return payload.Id(), nil
}

func (store *Store) UpdateCategory(ctx context.Context, id uint, cat CategoryData) error {
	// TODO refactor to use a struct with pointers for the update
	var err error
	if cat.Type != IncomeCategory && cat.Type != ExpenseCategory {
		return ErrWrongCategoryType
	}

	node := dbCategory{}
	err = store.categoryTree.GetNode(ctx, id, sharedTenant, &node)
	if err != nil {
		if errors.Is(err, closuretree.ErrNodeNotFound) {
			return fmt.Errorf("unable to get parent category: %w", ErrCategoryNotFound)
		}
		return fmt.Errorf("unable to get parent category: %w", err)
	}
	if node.Type != cat.Type {
		return ErrCategoryConstraintViolation
	}

	payload := dbCategory{
		Node:        closuretree.Node{},
		Name:        cat.Name,
		Description: cat.Description,
		Icon:        cat.Icon,
	}
	err = store.categoryTree.Update(ctx, id, &payload, sharedTenant)
	return handleErr(err)
}

func (store *Store) MoveCategory(ctx context.Context, id, newParentID uint) error {
	var err error
	node := dbCategory{}
	err = store.categoryTree.GetNode(ctx, id, sharedTenant, &node)
	if err != nil {
		if errors.Is(err, closuretree.ErrNodeNotFound) {
			return fmt.Errorf("unable to get parent category: %w", ErrCategoryNotFound)
		}
		return fmt.Errorf("unable to get parent category: %w", err)
	}

	// no-op if current parent is the new target
	// implementing this explicit no-op to keep compatibility with clients that send all data
	// instead of only updated fields, on update operations
	if node.ParentId == newParentID {
		return nil
	}

	// Only validate parent type if moving to a non-root parent.
	// Root (id=0) is a virtual node that doesn't exist in the tree,
	// and top-level categories can be of any type.
	if newParentID != 0 {
		newParent := dbCategory{}
		err = store.categoryTree.GetNode(ctx, newParentID, sharedTenant, &newParent)
		if err != nil {
			if errors.Is(err, closuretree.ErrNodeNotFound) {
				return fmt.Errorf("unable to get parent category: %w", ErrCategoryNotFound)
			}
			return fmt.Errorf("unable to get parent category: %w", err)
		}

		if node.Type != newParent.Type {
			return ErrCategoryConstraintViolation
		}
	}

	err = store.categoryTree.Move(ctx, id, newParentID, sharedTenant)
	return handleErr(err)
}

func (store *Store) GetCategory(ctx context.Context, id uint) (Category, error) {
	var err error
	node := dbCategory{}
	err = store.categoryTree.GetNode(ctx, id, sharedTenant, &node)
	if err != nil {
		return Category{}, fmt.Errorf("unable to get category: %w", handleErr(err))
	}
	category := Category{
		CategoryData: CategoryData{
			Name:        node.Name,
			Description: node.Description,
			Icon:        node.Icon,
			Type:        node.Type,
		},
		ID:       node.NodeId,
		ParentID: node.ParentId,
	}
	return category, nil
}

func (store *Store) DeleteCategoryRecursive(ctx context.Context, id uint) error {
	err := store.categoryTree.DeleteRecurse(ctx, id, sharedTenant)
	return handleErr(err)
}

type Category struct {
	CategoryData
	ID       uint
	ParentID uint
}

// ListDescendantCategories returns a flat list of all child categories of a given parent and a specific category type.
func (store *Store) ListDescendantCategories(ctx context.Context, parent uint, depth int, categoryType CategoryType) ([]Category, error) {
	data := &[]dbCategory{}
	err := store.categoryTree.Descendants(ctx, parent, depth, sharedTenant, data)
	if err != nil {
		return nil, handleErr(err)
	}
	var items []Category
	for _, item := range *data {
		if item.Type != categoryType {
			continue
		}
		add := Category{
			ID:       item.Id(),
			ParentID: item.Parent(),
			CategoryData: CategoryData{
				Name:        item.Name,
				Description: item.Description,
				Icon:        item.Icon,
				Type:        item.Type,
			},
		}
		items = append(items, add)
	}
	return items, nil
}

type categoryIDs struct {
	Category
	childrenIDs []uint
}

type categoryTree struct {
	Category
	children []*categoryTree
}

// getCategoryChildren queries all categories of a type and tenant and returns a flat list of ALL categories + the associated
// list of child ids for every single category.
// eg, for a tree like
// 0 - root
// 1 -  |- income (type income)
// 2 -  |    |-  salary
// 3 -  |- expense (type expense)
// 4 -  |    |-  general
// 5 -  |    |     | - groceries
// 6 -  |    |     | - restaurant
//
// the return for expense would be
// {<Expense Category detail>, children: 3,4,5,6} , {<general Category detail>, children: 4,5,6},
// {<groceries Category detail>, children: 5}, {<restaurant Category detail>, children: 6},
//
// This is a support function for generating a full income/expense report per category.
func (store *Store) getCategoryChildren(ctx context.Context, catType CategoryType) ([]categoryIDs, error) {
	got, err := store.ListDescendantCategories(ctx, 0, -1, catType)
	if err != nil {
		return nil, fmt.Errorf("unable to get income descendants %s", err.Error())
	}

	// transform got categories into categories trees
	var catTree []categoryTree
	for _, item := range got {
		catTree = append(catTree, categoryTree{
			Category: item,
		})
	}
	lookup := buildTreeWithDescendants(catTree)

	// build a new flat list where all the children are added
	reportIncomeList := make([]categoryIDs, len(got))

	var i int
	for _, node := range lookup {
		descendants := collectDescendants(node)
		ids := []uint{}
		for _, d := range descendants {
			ids = append(ids, d.ID)
		}
		reportIncomeList[i] = categoryIDs{
			Category: Category{
				CategoryData: CategoryData{
					Name:        node.Name,
					Description: node.Description,
					Icon:        node.Icon,
					Type:        node.Type,
				},
				ID:       node.ID,
				ParentID: node.ParentID,
			},
			childrenIDs: ids,
		}
		i++
	}
	return reportIncomeList, nil
}

// Collect all descendants including self.
func collectDescendants(node *categoryTree) []*categoryTree {
	result := []*categoryTree{node}
	for _, child := range node.children {
		result = append(result, collectDescendants(child)...)
	}
	return result
}

// builds a map of all items with all it's children referenced as pointers.
func buildTreeWithDescendants(nodes []categoryTree) map[uint]*categoryTree {
	// create lookup map
	lookup := make(map[uint]*categoryTree)
	for i := range nodes {
		lookup[nodes[i].ID] = &nodes[i]
	}

	// link children
	for i := range nodes {
		node := &nodes[i]
		if node.ParentID != 0 {
			parent := lookup[node.ParentID]
			parent.children = append(parent.children, node)
		}
	}

	return lookup
}
