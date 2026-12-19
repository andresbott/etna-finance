export interface FlatItem {
    id: number
    parentId?: number | null
}

export type TreeItem<T> = T & { children: TreeItem<T>[] }

// A node of PrimeVue's TreeTable. A type, not an interface: only a type fits PrimeVue's TreeNode, which has an index signature.
export type TableTreeNode<T> = {
    key: string
    data: T
    children?: TableTreeNode<T>[]
}

// buildTree takes a flat list of items and returns a tree object
// the flat list needs to be identified by id and parentId
export function buildTree<T extends FlatItem>(items: T[] | null | undefined): TreeItem<T>[] {
    if (!items || items.length === 0) return []

    const map = new Map<number, TreeItem<T>>()
    const roots: TreeItem<T>[] = []

    // create map
    items.forEach((item) => {
        map.set(item.id, { ...item, children: [] })
    })

    // build tree
    items.forEach((item) => {
        const node = map.get(item.id)!
        if (item.parentId) {
            const parent = map.get(item.parentId)
            if (parent) {
                parent.children.push(node)
            }
        } else {
            roots.push(node)
        }
    })
    return roots
}

// buildTreeForTable takes a flat list of items and returns a tree compatible with PrimeVue TreeTable
// items must have 'id' and optional 'parentId'
export function buildTreeForTable<T extends FlatItem>(items: T[] | undefined): TableTreeNode<T>[] {
    if (!items || items.length === 0) return []

    const map = new Map<number, TableTreeNode<T>>()
    const roots: TableTreeNode<T>[] = []

    // create map with nodes structured for TreeTable
    items.forEach((item) => {
        map.set(item.id, {
            key: String(item.id), // unique key required by TreeTable
            data: { ...item }, // original item data
            children: undefined // initialize as undefined
        })
    })

    // build tree
    items.forEach((item) => {
        const node = map.get(item.id)!
        if (item.parentId) {
            const parent = map.get(item.parentId)
            if (parent) {
                // initialize children if needed
                parent.children = parent.children || []
                parent.children.push(node)
            }
        } else {
            roots.push(node)
        }
    })

    return roots
}
