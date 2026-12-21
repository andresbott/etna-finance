// The types of licenses.mjs for licenses.test.ts: Node runs the script as plain JavaScript, and tsconfig.json has no
// allowJs.
export interface Override {
    license: string
    checked: string
}

export interface Policy {
    allowed: string[]
    overrides: Record<string, Override>
}

export function loadPolicy(path?: string): Policy
export function isAllowed(expression: string | undefined, allowed: string[]): boolean
export function verdict(
    name: string,
    version: string,
    license: string | undefined,
    policy: Policy
): { ok: boolean; license: string }
