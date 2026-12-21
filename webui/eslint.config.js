// ESLint flat config, run by `make ui-lint`. The recommended rule sets of ESLint, typescript-eslint and
// eslint-plugin-vue, then skip-formatting last, which turns off every rule Prettier already owns. Turn a rule off only
// with a comment saying why it is wrong here, never because the current code breaks it.
import js from '@eslint/js'
import pluginVue from 'eslint-plugin-vue'
import skipFormatting from '@vue/eslint-config-prettier/skip-formatting'
import tsParser from '@typescript-eslint/parser'
import tsPlugin from '@typescript-eslint/eslint-plugin'
import globals from 'globals'

export default [
    {
        name: 'app/files-to-lint',
        files: ['**/*.{js,mjs,cjs,jsx,ts,mts,tsx,vue}']
    },
    {
        name: 'app/files-to-ignore',
        ignores: ['**/dist/**', '**/dist-ssr/**', '**/coverage/**']
    },
    {
        name: 'app/language-options',
        languageOptions: {
            ecmaVersion: 'latest',
            sourceType: 'module',
            globals: {
                ...globals.browser,
                ...globals.node
            }
        }
    },
    js.configs.recommended,
    // The same set as `recommended` of the typescript-eslint package, which only bundles this plugin and the parser.
    ...tsPlugin.configs['flat/recommended'],
    // After typescript-eslint: its base config sets the TypeScript parser for every file, and this one puts
    // vue-eslint-parser back for .vue files.
    ...pluginVue.configs['flat/recommended'],
    {
        name: 'app/typescript-in-vue',
        files: ['**/*.vue'],
        languageOptions: {
            parserOptions: { parser: tsParser }
        }
    },
    skipFormatting
]
