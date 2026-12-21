import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useUiStore } from './uiStore'

describe('uiStore', () => {
    const originalInnerWidth = window.innerWidth

    function setWidth(value: number) {
        Object.defineProperty(window, 'innerWidth', { writable: true, configurable: true, value })
    }

    function resizeTo(value: number) {
        setWidth(value)
        window.dispatchEvent(new Event('resize'))
    }

    beforeEach(() => {
        setActivePinia(createPinia())
    })

    afterEach(() => {
        useUiStore().cleanupUi()
        setWidth(originalInnerWidth)
        vi.restoreAllMocks()
    })

    describe('initial state', () => {
        it.each([
            { width: 375, isNarrow: true, collapsed: true },
            { width: 1023, isNarrow: true, collapsed: true },
            { width: 1024, isNarrow: false, collapsed: false },
            { width: 1920, isNarrow: false, collapsed: false }
        ])('at $width px, sidebarCollapsed is $collapsed', ({ width, isNarrow, collapsed }) => {
            setWidth(width)
            const store = useUiStore()
            expect(store.sidebarCollapsed).toBe(collapsed)

            store.initUi()
            expect(store.sidebarCollapsed).toBe(collapsed)
            expect(store.isNarrow).toBe(isNarrow)
        })
    })

    describe.each([
        { name: 'wide', width: 1400 },
        { name: 'narrow', width: 390 }
    ])('actions on a $name screen', ({ width }) => {
        beforeEach(() => {
            setWidth(width)
        })

        it('expandSidebar expands, and stays expanded when called again', () => {
            const store = useUiStore()
            store.collapseSidebar()
            store.expandSidebar()
            expect(store.sidebarCollapsed).toBe(false)
            store.expandSidebar()
            expect(store.sidebarCollapsed).toBe(false)
        })

        it('collapseSidebar collapses, and stays collapsed when called again', () => {
            const store = useUiStore()
            store.expandSidebar()
            store.collapseSidebar()
            expect(store.sidebarCollapsed).toBe(true)
            store.collapseSidebar()
            expect(store.sidebarCollapsed).toBe(true)
        })

        it('toggleSidebar expands when collapsed', () => {
            const store = useUiStore()
            store.collapseSidebar()
            store.toggleSidebar()
            expect(store.sidebarCollapsed).toBe(false)
        })

        it('toggleSidebar collapses when expanded', () => {
            const store = useUiStore()
            store.expandSidebar()
            store.toggleSidebar()
            expect(store.sidebarCollapsed).toBe(true)
        })

        it('toggleSidebar twice returns to the original state', () => {
            const store = useUiStore()
            const before = store.sidebarCollapsed
            store.toggleSidebar()
            store.toggleSidebar()
            expect(store.sidebarCollapsed).toBe(before)
        })
    })

    it.each([
        { width: 390, expanded: true, overPage: true },
        { width: 390, expanded: false, overPage: false },
        { width: 1400, expanded: true, overPage: false },
        { width: 1400, expanded: false, overPage: false }
    ])(
        'sidebarOverPage is $overPage at $width px (expanded: $expanded)',
        ({ width, expanded, overPage }) => {
            setWidth(width)
            const store = useUiStore()
            if (expanded) store.expandSidebar()
            else store.collapseSidebar()

            expect(store.sidebarOverPage).toBe(overPage)
        }
    )

    describe('resize', () => {
        it.each([
            { name: 'wide', from: 1400, to: 1100 },
            { name: 'narrow', from: 390, to: 800 }
        ])('changes nothing when the width stays $name', ({ from, to }) => {
            setWidth(from)
            const store = useUiStore()
            store.initUi()
            store.toggleSidebar()
            const chosen = store.sidebarCollapsed

            resizeTo(to)

            expect(store.sidebarCollapsed).toBe(chosen)
        })

        it.each([true, false])(
            'collapses on narrow and restores the wide choice (collapsed: %s)',
            (collapsed) => {
                setWidth(1400)
                const store = useUiStore()
                store.initUi()
                if (collapsed) store.collapseSidebar()

                resizeTo(800)
                expect(store.isNarrow).toBe(true)
                expect(store.sidebarCollapsed).toBe(true)

                // What the user does on the narrow screen does not touch the wide choice.
                store.expandSidebar()

                resizeTo(1400)
                expect(store.isNarrow).toBe(false)
                expect(store.sidebarCollapsed).toBe(collapsed)
            }
        )

        it('is collapsed each time the width goes below 1024', () => {
            setWidth(800)
            const store = useUiStore()
            store.initUi()
            store.expandSidebar()

            resizeTo(1400)
            resizeTo(800)

            expect(store.sidebarCollapsed).toBe(true)
        })
    })

    describe('initUi and cleanupUi', () => {
        it('initUi collapses the sidebar on a narrow screen', () => {
            setWidth(1023)
            const store = useUiStore()
            store.expandSidebar()
            store.initUi()
            expect(store.sidebarCollapsed).toBe(true)
        })

        it('initUi reads the current width and adds the resize listener', () => {
            const addSpy = vi.spyOn(window, 'addEventListener')
            setWidth(800)
            const store = useUiStore()
            setWidth(1024)

            store.initUi()

            expect(store.sidebarCollapsed).toBe(false)
            expect(addSpy).toHaveBeenCalledWith('resize', expect.any(Function))
        })

        it('cleanupUi removes the resize listener', () => {
            const removeSpy = vi.spyOn(window, 'removeEventListener')

            const store = useUiStore()
            store.cleanupUi()

            expect(removeSpy).toHaveBeenCalledWith('resize', expect.any(Function))
        })

        it('initUi then cleanupUi properly manages the listener', () => {
            const addSpy = vi.spyOn(window, 'addEventListener')
            const removeSpy = vi.spyOn(window, 'removeEventListener')

            const store = useUiStore()
            store.initUi()
            store.cleanupUi()

            expect(addSpy).toHaveBeenCalledTimes(1)
            expect(removeSpy).toHaveBeenCalledTimes(1)

            resizeTo(800)
            expect(store.isNarrow).toBe(false)
        })
    })
})
