# CarbonUI

This template should help get you started developing with Vue 3 in Vite.

## Recommended IDE Setup

[VSCode](https://code.visualstudio.com/) + [Volar](https://marketplace.visualstudio.com/items?itemName=Vue.volar) (and disable Vetur).

## Customize configuration

See [Vite Configuration Reference](https://vitejs.dev/config/).

## Project Setup

```sh
nvm use   # Node/npm version pinned in ../.nvmrc
npm ci
```

Run `npm install` only to add or update dependencies, and commit the `package-lock.json` it writes.

### Compile and Hot-Reload for Development

```sh
npm run dev
```

### Compile and Minify for Production

```sh
npm run build
```

### Run Unit Tests with [Vitest](https://vitest.dev/)

```sh
npm test
```

With the coverage thresholds of `vitest.config.ts` (report in `coverage/`):

```sh
npm run test:coverage
```

### Check the Types with vue-tsc

```sh
npm run type-check
```

### Lint with [ESLint](https://eslint.org/)

```sh
npm run lint      # report only, a warning fails it too
npm run lint:fix  # fix what ESLint can
```

### Format with [Prettier](https://prettier.io/)

```sh
npm run format        # write
npm run format:check  # report only
```
