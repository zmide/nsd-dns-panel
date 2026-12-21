import { computed, defineComponent, onMounted, onUnmounted, ref, watch } from 'vue';
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router';
import {
	Activity,
	AlertCircle,
	BarChart3,
	CheckCircle2,
	ChevronRight,
	Cloud,
	Globe,
	History,
	Languages,
	ListFilter,
	Moon,
	RefreshCw,
	Server,
	Settings,
	Sun,
	X,
} from '@lucide/vue';
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select';
import {
	activeZone,
	loading,
	loadZoneDetail,
	notice,
	refreshOverview,
	startSyncStream,
	stopSyncStream,
	t,
	zones,
} from '@/lib/api';
import { language, setLanguage } from '@/lib/i18n';
import s from '@/styles/shell.module.scss';

export default defineComponent({
	name: 'App',
	setup() {
		const route = useRoute();
		const router = useRouter();
		const dark = ref(document.documentElement.dataset.theme === 'dark');

		function toggleTheme() {
			dark.value = !dark.value;
			const mode = dark.value ? 'dark' : 'light';
			document.documentElement.dataset.theme = mode;
			document.documentElement.classList.toggle('dark', dark.value);
			document.documentElement.classList.toggle('light', !dark.value);
			try {
				localStorage.setItem('nsd.theme', mode);
			} catch {}
		}

		const currentZoneId = computed(() => (typeof route.params.id === 'string' ? route.params.id : ''));

		watch(
			currentZoneId,
			(id) => {
				if (id) {
					void loadZoneDetail(id).catch(() => {});
				}
			},
			{ immediate: true },
		);

		onMounted(() => {
			void refreshOverview();
			startSyncStream();
		});

		onUnmounted(() => {
			stopSyncStream();
		});

		function onSelectZone(id: string) {
			if (!id) {
				void router.push('/');
				return;
			}
			const targetRoute =
				route.name === 'settings' || route.name === 'analytics' || route.name === 'revisions'
					? String(route.name)
					: 'records';
			void router.push({ name: targetRoute, params: { id } });
		}

		return () => {
			const zid = currentZoneId.value || zones.value[0]?.id || '';
			const zDetail = currentZoneId.value ? activeZone.value : undefined;
			const syncClass =
				zDetail?.syncStatus === 'synced'
					? s.syncSynced
					: zDetail?.syncStatus === 'failed'
						? s.syncFail
						: s.syncWarn;

			const syncLabel =
				zDetail?.syncStatus === 'synced'
					? t('已同步', 'Synced')
					: zDetail?.syncStatus === 'failed'
						? t('同步异常', 'Sync Failed')
						: t('同步中', 'Syncing');

			return (
				<div class={s.shell}>
					<aside class={s.sidebar}>
						<RouterLink to="/" class={s.brand}>
							<div class={s.brandLogo}>
								<Cloud size={18} />
							</div>
							<div class={s.brandText}>
								<strong>NSD DNS</strong>
								<small>{t('DNS 解析管理', 'DNS Management')}</small>
							</div>
						</RouterLink>

						<div class={s.zonePicker}>
							<Globe size={15} class={s.zonePickerIcon} />
							<NativeSelect
								class={s.zonePickerSelect}
								aria-label={t('切换域名', 'Switch domain')}
								modelValue={currentZoneId.value}
								onChange={onSelectZone}
							>
								<NativeSelectOption value="">{t('全部域名', 'All Domains')}</NativeSelectOption>
								{zones.value.map((z) => (
									<NativeSelectOption key={z.id} value={z.id}>
										{z.name}
									</NativeSelectOption>
								))}
							</NativeSelect>
						</div>

						{zid && (
							<div class={s.navSection}>
								<div class={s.navTitle}>{t('域名管理', 'Domain')}</div>
								<RouterLink
									to={{ name: 'records', params: { id: zid } }}
									class={[s.navLink, route.name === 'records' && s.active]}
								>
									<ListFilter size={16} />
									{t('DNS 记录', 'DNS Records')}
								</RouterLink>
								<RouterLink
									to={{ name: 'settings', params: { id: zid } }}
									class={[s.navLink, route.name === 'settings' && s.active]}
								>
									<Settings size={16} />
									{t('DNS 设置与 DNSSEC', 'Settings & DNSSEC')}
								</RouterLink>
								<RouterLink
									to={{ name: 'analytics', params: { id: zid } }}
									class={[s.navLink, route.name === 'analytics' && s.active]}
								>
									<BarChart3 size={16} />
									{t('流量分析', 'Analytics')}
								</RouterLink>
								<RouterLink
									to={{ name: 'revisions', params: { id: zid } }}
									class={[s.navLink, route.name === 'revisions' && s.active]}
								>
									<History size={16} />
									{t('变更历史', 'Change History')}
								</RouterLink>
							</div>
						)}

						<div class={s.navSection}>
							<div class={s.navTitle}>{t('系统管理', 'System')}</div>
							<RouterLink to="/" class={[s.navLink, route.name === 'zones' && s.active]}>
								<Globe size={16} />
								{t('域名列表', 'Domains')}
							</RouterLink>
							<RouterLink to="/analytics" class={[s.navLink, route.name === 'global-analytics' && s.active]}>
								<BarChart3 size={16} />
								{t('全局流量分析', 'Global Analytics')}
							</RouterLink>
							<RouterLink to="/cluster" class={[s.navLink, route.name === 'cluster' && s.active]}>
								<Server size={16} />
								{t('服务器节点', 'DNS Servers')}
							</RouterLink>
						</div>

						<div class={s.spacer} />

						<div class={s.prefs}>
							<button
								class={s.prefBtn}
								onClick={() => setLanguage(language.value === 'zh' ? 'en' : 'zh')}
								title={t('切换语言', 'Switch language')}
							>
								<Languages size={15} />
								<span>{language.value === 'zh' ? 'English' : '简体中文'}</span>
							</button>
							<button
								class={s.prefBtn}
								onClick={toggleTheme}
								aria-label={t('切换深浅色主题', 'Toggle theme')}
								title={dark.value ? t('浅色模式', 'Light mode') : t('深色模式', 'Dark mode')}
							>
								{dark.value ? <Sun size={15} /> : <Moon size={15} />}
							</button>
						</div>
					</aside>

					<div class={s.column}>
						<header class={s.topbar}>
							<div class={s.breadcrumb}>
								<RouterLink to="/">{t('控制台', 'Dashboard')}</RouterLink>
								{zDetail && (
									<>
										<ChevronRight size={14} />
										<strong>{zDetail.name}</strong>
									</>
								)}
							</div>
							<div class={s.topActions}>
								{zDetail && (
									<span class={[s.syncPill, syncClass]}>
										<Activity size={13} />
										{syncLabel} · {t('版本', 'Serial')} {String(zDetail.serial)}
									</span>
								)}
								<button
									class={s.prefBtn}
									onClick={() => void refreshOverview()}
									disabled={loading.value}
									title={t('刷新', 'Refresh')}
								>
									<RefreshCw size={15} class={loading.value ? s.spin : ''} />
								</button>
							</div>
						</header>

						<main class={s.main}>
							<RouterView key={route.fullPath} />
						</main>
					</div>

					{notice.value && (
						<div class={[s.toast, notice.value.error && s.toastErr]} role={notice.value.error ? 'alert' : 'status'}>
							{notice.value.error ? <AlertCircle size={18} /> : <CheckCircle2 size={18} />}
							<span>{notice.value.message}</span>
							<button
								aria-label={t('关闭', 'Close')}
								onClick={() => {
									notice.value = undefined;
								}}
							>
								<X size={15} />
							</button>
						</div>
					)}
				</div>
			);
		};
	},
});
