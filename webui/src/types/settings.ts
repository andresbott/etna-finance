/** The settings that the user can change in the UI. */
export interface UserSettings {
    dateFormat: string
    investmentInstruments: boolean
    rsu: boolean
    financialSimulator: boolean
    taxSimulator: boolean
    paperTrading: boolean
    pensionSimulator: boolean
    mortgageSimulator: boolean
}

/** The optional features, each with its switch. */
export type FeatureKey = Exclude<keyof UserSettings, 'dateFormat'>

/** All settings: the ones of the user, and the ones that only the config file changes. */
export interface Settings extends UserSettings {
    mainCurrency: string
    currencies: string[]
    maxAttachmentSizeMB: number
    version: string
    /** The features that cannot be turned off now, with the reason. */
    required?: Partial<Record<FeatureKey, string>>
    marketDataSymbols?: string[]
}
