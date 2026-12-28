export interface CategoryPattern {
    pattern: string
    isRegex: boolean
}

export interface Category {
    id: number
    parentId?: number
    name: string
    description?: string
    icon?: string
    patterns: CategoryPattern[]
}

export interface CreateIncomeCategoryDTO {
    name: string
    description?: string
    parentId?: number | null
    icon?: string
    patterns?: CategoryPattern[]
}

export interface UpdateIncomeCategoryDTO {
    name?: string
    description?: string
    parentId?: number | null
    icon?: string
    patterns?: CategoryPattern[]
}

export interface ExpenseCategory {
    id: number
    parentId?: number
    name: string
    description?: string
    icon?: string
    patterns: CategoryPattern[]
}

export interface CreateExpenseCategoryDTO {
    name: string
    description?: string
    parentId?: number | null
    icon?: string
    patterns?: CategoryPattern[]
}

export interface UpdateExpenseCategoryDTO {
    name?: string
    description?: string
    parentId?: number | null
    icon?: string
    patterns?: CategoryPattern[]
}
