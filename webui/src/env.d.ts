/// <reference types="vite/client" />

interface ImportMetaEnv {
    readonly VITE_SERVER_URL_V0: string
    // add any other env vars here
}

interface ImportMeta {
    readonly env: ImportMetaEnv
}
