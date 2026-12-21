// Tile UI registry helpers used by the local UI primitives.
export type ButtonVariant = 'default' | 'destructive' | 'outline' | 'secondary' | 'ghost' | 'link';
export type ButtonSize = 'default' | 'xs' | 'sm' | 'lg' | 'icon' | 'icon-xs' | 'icon-sm' | 'icon-lg';

function pascal(value: string) {
	return value
		.split('-')
		.map((part) => part[0].toUpperCase() + part.slice(1))
		.join('');
}

export function getButtonStyleKeys(variant: ButtonVariant, size: ButtonSize) {
	return { base: 'button', variant: `variant${pascal(variant)}`, size: `size${pascal(size)}` };
}

export function isButtonDisabled(disabled: boolean, loading: boolean) {
	return disabled || loading;
}

export type BadgeVariant = ButtonVariant;
export function getBadgeStyleKeys(variant: BadgeVariant) {
	return { base: 'badge', variant: `variant${pascal(variant)}` };
}

export type CardElement = 'div' | 'article' | 'section';
export const cardStyleKeys = {
	card: 'card',
	header: 'cardHeader',
	title: 'cardTitle',
	description: 'cardDescription',
	action: 'cardAction',
	content: 'cardContent',
	footer: 'cardFooter',
};

export interface InputBaseProps {
	controlSize?: 'default' | 'xs' | 'sm' | 'lg';
}

export function getInputIds(id: string) {
	return { input: id, error: `${id}-error`, helper: `${id}-helper` };
}

export function getInputAriaProps(ids: ReturnType<typeof getInputIds>, error?: string, helperText?: string) {
	return {
		'aria-invalid': !!error || undefined,
		'aria-describedby': error ? ids.error : helperText ? ids.helper : undefined,
	};
}

export type NativeSelectSize = 'sm' | 'default';
export type NativeSelectState = 'empty' | 'selected';
export function getNativeSelectState(value?: string): NativeSelectState {
	return value ? 'selected' : 'empty';
}
export const nativeSelectStyleKeys = {
	wrapper: 'wrapper',
	select: 'select',
	icon: 'icon',
	option: 'option',
	optGroup: 'optGroup',
} as const;

export function getTextareaIds(id: string) {
	return { textarea: id, error: `${id}-error`, helper: `${id}-helper` };
}

export function getTextareaAriaProps(ids: ReturnType<typeof getTextareaIds>, error?: string, helperText?: string) {
	return {
		'aria-invalid': !!error || undefined,
		'aria-describedby': error ? ids.error : helperText ? ids.helper : undefined,
	};
}

export type CheckboxCheckedState = boolean | 'indeterminate';
export type CheckboxState = 'checked' | 'unchecked' | 'mixed';
export function getCheckboxState(checked: CheckboxCheckedState): CheckboxState {
	if (checked === 'indeterminate') {
		return 'mixed';
	}
	return checked ? 'checked' : 'unchecked';
}
export function getNextCheckboxState(checked: CheckboxCheckedState): CheckboxCheckedState {
	return checked === true ? false : true;
}
export const checkboxStyleKeys = {
	root: 'root',
	indicator: 'indicator',
} as const;

export type SwitchSize = 'default' | 'sm';
export type SwitchState = 'checked' | 'unchecked';
export function getSwitchState(checked: boolean): SwitchState {
	return checked ? 'checked' : 'unchecked';
}
export const switchStyleKeys = {
	root: 'root',
	thumb: 'thumb',
} as const;
