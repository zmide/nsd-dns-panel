import { defineComponent, computed, h, ref, type PropType } from 'vue';
import { checkboxStyleKeys, getCheckboxState, getNextCheckboxState } from '../lib/core';
import type { CheckboxCheckedState } from '../lib/core';
import styles from './checkbox.module.scss';

export const Checkbox = defineComponent({
	name: 'Checkbox',
	props: {
		modelValue: {
			type: [Boolean, String] as PropType<boolean | 'indeterminate'>,
			default: undefined,
		},
		defaultChecked: {
			type: [Boolean, String] as PropType<boolean | 'indeterminate'>,
			default: false,
		},
		disabled: { type: Boolean, default: false },
	},
	emits: ['update:modelValue', 'change'],
	setup(props, { emit }) {
		const internalChecked = ref<CheckboxCheckedState>(props.defaultChecked);
		const isChecked = computed<CheckboxCheckedState>(() =>
			props.modelValue !== undefined ? (props.modelValue === 'indeterminate' ? 'indeterminate' : !!props.modelValue) : internalChecked.value,
		);
		const state = computed(() => getCheckboxState(isChecked.value));
		const ariaChecked = computed(() => (state.value === 'checked' ? 'true' : state.value === 'mixed' ? 'mixed' : 'false'));

		function handleClick() {
			const next = getNextCheckboxState(isChecked.value);
			if (props.modelValue === undefined) {
				internalChecked.value = next;
			}
			emit('update:modelValue', next);
			emit('change', next);
		}

		return () =>
			h(
				'button',
				{
					type: 'button',
					role: 'checkbox',
					'aria-checked': ariaChecked.value,
					'data-state': state.value,
					disabled: props.disabled,
					class: styles[checkboxStyleKeys.root],
					onClick: handleClick,
				},
				[
					h('span', { class: styles[checkboxStyleKeys.indicator] }, [
						state.value === 'checked'
							? h(
									'svg',
									{
										xmlns: 'http://www.w3.org/2000/svg',
										viewBox: '0 0 24 24',
										fill: 'none',
										stroke: 'currentColor',
										'stroke-width': '3',
										'stroke-linecap': 'round',
										'stroke-linejoin': 'round',
									},
									[h('path', { d: 'M20 6 9 17l-5-5' })],
								)
							: null,
						state.value === 'mixed'
							? h(
									'svg',
									{
										xmlns: 'http://www.w3.org/2000/svg',
										viewBox: '0 0 24 24',
										fill: 'none',
										stroke: 'currentColor',
										'stroke-width': '3',
										'stroke-linecap': 'round',
									},
									[h('path', { d: 'M5 12h14' })],
								)
							: null,
					]),
				],
			);
	},
});

export default Checkbox;
