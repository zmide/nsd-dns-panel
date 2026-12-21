// Tile UI registry helpers used by the local Button and Input primitives.
export type ButtonVariant = 'default' | 'destructive' | 'outline' | 'secondary' | 'ghost' | 'link';
export type ButtonSize = 'default' | 'xs' | 'sm' | 'lg' | 'icon' | 'icon-xs' | 'icon-sm' | 'icon-lg';

function pascal(value: string) {
	return value.split('-').map(part => part[0].toUpperCase() + part.slice(1)).join('');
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
	card: 'card', header: 'cardHeader', title: 'cardTitle', description: 'cardDescription',
	action: 'cardAction', content: 'cardContent', footer: 'cardFooter',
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
