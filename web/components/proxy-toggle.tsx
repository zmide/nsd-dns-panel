import { defineComponent } from 'vue';
import { Cloud, CloudOff } from '@lucide/vue';
import { t } from '@/lib/api';
import p from '@/styles/pages.module.scss';

export default defineComponent({
	name: 'ProxyToggle',
	props: {
		proxied: { type: Boolean, required: true },
		proxiable: { type: Boolean, default: true },
		disabled: { type: Boolean, default: false },
	},
	emits: ['toggle'],
	setup(props, { emit }) {
		return () => {
			if (!props.proxiable) {
				return (
					<span class={[p.proxyBtn, p.proxiedOff]} style={{ opacity: 0.65, cursor: 'default' }}>
						<CloudOff size={14} />
						{t('仅 DNS', 'DNS only')}
					</span>
				);
			}
			return (
				<button
					type="button"
					disabled={props.disabled}
					class={[p.proxyBtn, props.proxied ? p.proxiedOn : p.proxiedOff]}
					onClick={() => emit('toggle', !props.proxied)}
					title={
						props.proxied
							? t('已开启代理（解析到 Edge Proxy Pool）', 'Proxied (resolves to Edge Proxy Pool)')
							: t('仅 DNS 解析（直接返回源站）', 'DNS only (resolves directly to origin)')
					}
				>
					{props.proxied ? <Cloud size={14} /> : <CloudOff size={14} />}
					{props.proxied ? t('已代理', 'Proxied') : t('仅 DNS', 'DNS only')}
				</button>
			);
		};
	},
});
