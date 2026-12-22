import DatePicker from 'primevue/datepicker'

interface Picker {
    input: HTMLInputElement
    rawValue: unknown
    formatValue: (value: unknown) => string
}
type Handler = (this: Picker, event: Event) => void

const { methods } = DatePicker as unknown as { methods: { onInput: Handler; onBlur: Handler } }

/** The length of a complete date in the format of the picker. All formats have a fixed length. */
const fullLength = (picker: Picker) => picker.formatValue(new Date(2000, 11, 31)).length

/**
 * The date picker of PrimeVue for typed dates. PrimeVue reads the text after each key and writes the date back, so
 * "2025-08-1" becomes "2025-08-01" before the user can type the 6 of "2025-08-16". This one reads the text only when
 * it is complete, and a shorter one like "2025-8-6" when the field loses the focus.
 */
export default {
    ...(DatePicker as object),
    methods: {
        ...methods,
        onInput(this: Picker, event: Event) {
            const { length } = (event.target as HTMLInputElement).value
            if (length === 0 || length >= fullLength(this)) methods.onInput.call(this, event)
        },
        onBlur(this: Picker, event: Event) {
            const { value } = event.target as HTMLInputElement
            if (value !== this.formatValue(this.rawValue)) methods.onInput.call(this, event)
            methods.onBlur.call(this, event)
        }
    }
} as unknown as typeof DatePicker
