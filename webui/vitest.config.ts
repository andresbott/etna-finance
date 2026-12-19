import { availableParallelism } from 'node:os'
import { fileURLToPath } from 'node:url'
import { mergeConfig, defineConfig } from 'vitest/config'
import viteConfig from './vite.config.ts'

export default mergeConfig(
    viteConfig,
    defineConfig({
        test: {
            environment: 'jsdom',
            exclude: ['node_modules', 'dist', 'e2e/*'],
            root: fileURLToPath(new URL('./', import.meta.url)),
            // Four workers at most, so that CI and local runs behave alike, and no more than the machine has CPUs.
            maxWorkers: Math.min(4, availableParallelism()),
            // `make ui-coverage` (npm run test:coverage) gates on these. Report in webui/coverage/ (gitignored).
            coverage: {
                provider: 'v8',
                // Without include, only files that a test loads count, and the total reads about 77%.
                include: ['src/**', 'scripts/**'],
                // `make license-check` runs scripts/license-check.mjs itself.
                exclude: ['src/test/**', 'src/main.ts', 'scripts/license-check.mjs', '**/*.d.ts'],
                reporter: ['text-summary', 'html'],
                // A floor, not a target: the coverage measured on 2026-12-19 (statements 33.46, branches
                // 29.47, functions 26.35, lines 33.51), each rounded down to a multiple of 5. Raise them as
                // coverage grows; never lower one to make a change pass.
                thresholds: {
                    statements: 30,
                    branches: 25,
                    functions: 25,
                    lines: 30
                }
            }
        }
    })
)
