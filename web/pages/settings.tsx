import { computed, defineComponent, onMounted, reactive, ref, watch } from 'vue';
import { CheckCircle2, Copy, Globe, KeyRound, RefreshCw, Save, ShieldCheck, ShieldOff } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select';
import { Switch } from '@/components/ui/switch';
import {
	activeZone,
	client,
	errorMessage,
	loadZoneDetail,
	notify,
	refreshOverview,
	SELECT,
	t,
	type DnssecStatus,
} from '@/lib/api';
import { useRoute } from 'vue-router';
import p from '@/styles/pages.module.scss';

export default defineComponent({
	name: 'SettingsPage',
	setup() {
		const route = useRoute();
		const zoneId = computed(() => String(route.params.id || ''));

		const dnssec = ref<DnssecStatus>();
		const savingSettings = ref(false);
		const dnssecBusy = ref(false);

		const form = reactive({
			pattern: 'default',
			paused: false,
			primaryNs: '',
			adminEmail: '',
			nameserversText: '',
			soaRefresh: 7200,
			soaRetry: 900,
			soaExpire: 1209600,
			soaMinimum: 300,
			defaultTtl: 300,
			flattenMode: 'apex',
			catalogEnabled: true,
			catalogGroup: '',
		});

		function hydrateFromZone() {
			const z = activeZone.value;
			if (!z) return;
			form.pattern = z.pattern || 'default';
			form.paused = z.paused;
			form.primaryNs = z.primaryNs;
			form.adminEmail = z.adminEmail;
			form.nameserversText = z.nameservers.join(', ');
			form.soaRefresh = Number(z.soaRefresh);
			form.soaRetry = Number(z.soaRetry);
			form.soaExpire = Number(z.soaExpire);
			form.soaMinimum = Number(z.soaMinimum);
			form.defaultTtl = Number(z.defaultTtl);
			form.flattenMode = z.flattenMode || 'apex';
			form.catalogEnabled = z.catalogEnabled;
			form.catalogGroup = z.catalogGroup || '';
		}

		async function loadAll() {
			if (!zoneId.value) return;
			try {
				await loadZoneDetail(zoneId.value);
				hydrateFromZone();
				dnssec.value = (await client.getDnssec({
					zoneId: zoneId.value,
					$select: SELECT.dnssecStatus,
				})) as unknown as DnssecStatus;
			} catch (err) {
				notify(errorMessage(err), true);
			}
		}

		onMounted(() => void loadAll());
		watch(zoneId, () => void loadAll());

		function parseList(raw: string): string[] {
			return raw
				.split(/[\s,]+/)
				.map((v) => v.trim())
				.filter(Boolean);
		}

		async function saveSettings(e: Event) {
			e.preventDefault();
			savingSettings.value = true;
			try {
				await client.updateZoneSettings({
					input: {
						id: zoneId.value,
						pattern: form.pattern.trim() || null,
						paused: form.paused,
						primaryNs: form.primaryNs.trim() || null,
						adminEmail: form.adminEmail.trim() || null,
						soaRefresh: BigInt(form.soaRefresh),
						soaRetry: BigInt(form.soaRetry),
						soaExpire: BigInt(form.soaExpire),
						soaMinimum: BigInt(form.soaMinimum),
						defaultTtl: BigInt(form.defaultTtl),
						flattenMode: form.flattenMode,
						catalogEnabled: form.catalogEnabled,
						catalogGroup: form.catalogGroup.trim(),
						nameservers: parseList(form.nameserversText),
					},
					$select: SELECT.zoneDetail,
				});
				notify(t('DNS 设置已保存并生效', 'DNS settings saved'));
				await Promise.all([loadAll(), refreshOverview()]);
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				savingSettings.value = false;
			}
		}

		async function enableDnssec() {
			dnssecBusy.value = true;
			try {
				dnssec.value = (await client.enableDnssec({
					zoneId: zoneId.value,
					$select: SELECT.dnssecStatus,
				})) as unknown as DnssecStatus;
				notify(t('DNSSEC 已启用，请将下方 DS 记录添加到您的域名注册商', 'DNSSEC enabled — add the DS record at your registrar'));
				await Promise.all([loadZoneDetail(zoneId.value), refreshOverview()]);
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				dnssecBusy.value = false;
			}
		}

		async function rolloverDnssec() {
			dnssecBusy.value = true;
			try {
				dnssec.value = (await client.rolloverDnssec({
					zoneId: zoneId.value,
					$select: SELECT.dnssecStatus,
				})) as unknown as DnssecStatus;
				notify(t('签名密钥轮换完成', 'ZSK rolled over and re-signed'));
				await loadZoneDetail(zoneId.value);
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				dnssecBusy.value = false;
			}
		}

		async function disableDnssec() {
			if (!window.confirm(t('确定关闭 DNSSEC 签名吗？请先在注册商移除 DS 记录。', 'Disable DNSSEC? Remove the DS record from your registrar first.'))) {
				return;
			}
			dnssecBusy.value = true;
			try {
				dnssec.value = (await client.disableDnssec({
					zoneId: zoneId.value,
					$select: SELECT.dnssecStatus,
				})) as unknown as DnssecStatus;
				notify(t('DNSSEC 已关闭', 'DNSSEC disabled'));
				await Promise.all([loadZoneDetail(zoneId.value), refreshOverview()]);
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				dnssecBusy.value = false;
			}
		}

		async function copyText(val: string, label: string) {
			try {
				await navigator.clipboard.writeText(val);
				notify(t(`已复制 ${label}`, `Copied ${label}`));
			} catch {
				notify(label);
			}
		}

		return () => {
			const zone = activeZone.value;
			if (!zone) {
				return <div class={p.emptyState}>{t('正在加载设置…', 'Loading settings…')}</div>;
			}

			return (
				<div class={p.page}>
					<div class={p.pageHeader}>
						<div>
							<h1>{t(`DNS 设置与 DNSSEC · ${zone.name}`, `DNS Settings & DNSSEC · ${zone.name}`)}</h1>
							<p class={p.subtitle}>
								{t(
									'配置域名的 DNSSEC 安全签名、CNAME 扁平化与基础权威解析参数。',
									'Configure DNSSEC signing, CNAME flattening, and authoritative domain settings.',
								)}
							</p>
						</div>
					</div>

					{/* DNSSEC Card */}
					<div class={p.panel}>
						<div class={p.panelHeader}>
							<div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
								<ShieldCheck size={18} style={{ color: dnssec.value?.enabled ? 'var(--cf-success)' : 'var(--cf-muted)' }} />
								<div>
									<h2>DNSSEC</h2>
									<p class={p.subtitle}>
										{t(
											'开启后自动为域名生成加密签名，防止解析劫持。启用后请将 DS 记录添加到域名注册商。',
											'Automatically signs your DNS records to protect visitors from spoofing. Add the DS record at your registrar.',
										)}
									</p>
								</div>
							</div>
							<div style={{ display: 'flex', gap: '8px', alignItems: 'center' }}>
								{dnssec.value?.enabled ? (
									<>
										<span class={p.pillOk}>
											<CheckCircle2 size={13} />
											ACTIVE
										</span>
										<Button variant="outline" size="sm" loading={dnssecBusy.value} onClick={() => void rolloverDnssec()}>
											<RefreshCw size={14} />
											{t('轮换 ZSK', 'Rollover ZSK')}
										</Button>
										<Button variant="destructive" size="sm" loading={dnssecBusy.value} onClick={() => void disableDnssec()}>
											<ShieldOff size={14} />
											{t('关闭 DNSSEC', 'Disable DNSSEC')}
										</Button>
									</>
								) : (
									<Button size="sm" loading={dnssecBusy.value} onClick={() => void enableDnssec()}>
										<KeyRound size={14} />
										{t('一键开启 DNSSEC', 'Enable DNSSEC')}
									</Button>
								)}
							</div>
						</div>
						{dnssec.value?.enabled && (
							<div class={p.panelBody}>
								<div class={p.kpiGrid}>
									<div class={p.kpiCard}>
										<span>{t('密钥标签 (Key Tag)', 'Key Tag')}</span>
										<strong class={p.mono}>{String(dnssec.value.keyTag)}</strong>
									</div>
									<div class={p.kpiCard}>
										<span>{t('签名算法 (Algorithm)', 'Algorithm')}</span>
										<strong class={p.mono} style={{ fontSize: '15px' }}>
											{dnssec.value.algorithm} ({String(dnssec.value.algorithmCode)})
										</strong>
									</div>
									<div class={p.kpiCard}>
										<span>{t('摘要类型 (Digest Type)', 'Digest Type')}</span>
										<strong class={p.mono} style={{ fontSize: '15px' }}>
											{dnssec.value.digestAlgorithm} ({String(dnssec.value.digestType)})
										</strong>
									</div>
									<div class={p.kpiCard}>
										<span>{t('RRSIG 有效期至', 'RRSIG Valid Until')}</span>
										<strong class={p.mono} style={{ fontSize: '13px' }}>
											{dnssec.value.signatureValidUntil || '-'}
										</strong>
									</div>
								</div>

								<div class={p.field}>
									<label>{t('DS 记录 (添加到域名注册商)', 'DS Record (Add to your domain registrar)')}</label>
									<div class={p.codeBox}>
										<span>{dnssec.value.dsRecord}</span>
										<Button
											variant="outline"
											size="xs"
											onClick={() => void copyText(dnssec.value!.dsRecord, 'DS Record')}
										>
											<Copy size={13} />
											{t('复制', 'Copy')}
										</Button>
									</div>
								</div>

								<div class={p.field}>
									<label>{t('摘要 (Digest)', 'Digest')}</label>
									<div class={p.codeBox}>
										<span>{dnssec.value.digest}</span>
										<Button
											variant="outline"
											size="xs"
											onClick={() => void copyText(dnssec.value!.digest, 'Digest')}
										>
											<Copy size={13} />
											{t('复制', 'Copy')}
										</Button>
									</div>
								</div>
							</div>
						)}
					</div>

					{/* Settings Form */}
					<form class={p.page} onSubmit={saveSettings}>
						<div class={p.panel}>
							<div class={p.panelHeader}>
								<div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
									<Globe size={18} style={{ color: 'var(--cf-accent)' }} />
									<div>
										<h2>{t('CNAME 扁平化', 'CNAME Flattening')}</h2>
										<p class={p.subtitle}>
											{t(
												'RFC 1034 不允许在根域名 @ 直接发布 CNAME；开启后控制面会定时解析上游目标并下发权威 A / AAAA 记录。',
												'RFC 1034 forbids CNAME at the zone apex (@). When enabled, CNAME targets are resolved into authoritative A/AAAA records automatically.',
											)}
										</p>
									</div>
								</div>
							</div>
							<div class={p.panelBody}>
								<div class={p.formGrid}>
									<div class={p.field} style={{ maxWidth: '320px' }}>
										<label>{t('CNAME 扁平化模式', 'CNAME Flattening')}</label>
										<NativeSelect
											modelValue={form.flattenMode}
											onChange={(v: string) => (form.flattenMode = v)}
										>
											<NativeSelectOption value="apex">{t('仅扁平化根域名 @ (推荐)', 'Flatten at apex (recommended)')}</NativeSelectOption>
											<NativeSelectOption value="all">{t('扁平化所有 CNAME', 'Flatten all CNAMEs')}</NativeSelectOption>
											<NativeSelectOption value="disabled">{t('关闭 (不允许根域名 CNAME)', 'Disabled')}</NativeSelectOption>
										</NativeSelect>
									</div>
								</div>
							</div>
						</div>

						<div class={p.panel}>
							<div class={p.panelHeader}>
								<div>
									<h2>{t('名称服务器与高级参数', 'Nameservers & Advanced Settings')}</h2>
									<p class={p.subtitle}>
										{t(
											'自定义域名的名称服务器、默认 TTL 与缓存刷新时间。',
											'Customize nameservers, default TTL, and SOA refresh timers.',
										)}
									</p>
								</div>
								<Button type="submit" size="sm" loading={savingSettings.value}>
									<Save size={14} />
									{t('保存设置', 'Save Settings')}
								</Button>
							</div>
							<div class={p.panelBody}>
								<div class={p.formGrid}>
									<div class={p.field}>
										<label>{t('服务器分组', 'Server Group')}</label>
										<Input
											class={p.mono}
											modelValue={form.pattern}
											{...{ 'onUpdate:modelValue': (v: string) => (form.pattern = v) }}
										/>
									</div>
									<div class={p.field}>
										<label>{t('主名称服务器 (Primary NS)', 'Primary NS')}</label>
										<Input
											class={p.mono}
											modelValue={form.primaryNs}
											{...{ 'onUpdate:modelValue': (v: string) => (form.primaryNs = v) }}
										/>
									</div>
									<div class={p.field}>
										<label>{t('管理员邮箱', 'Admin Email')}</label>
										<Input
											class={p.mono}
											modelValue={form.adminEmail}
											{...{ 'onUpdate:modelValue': (v: string) => (form.adminEmail = v) }}
										/>
									</div>
									<div class={p.field}>
										<label>{t('名称服务器列表 (逗号分隔)', 'Nameservers')}</label>
										<Input
											class={p.mono}
											modelValue={form.nameserversText}
											{...{ 'onUpdate:modelValue': (v: string) => (form.nameserversText = v) }}
										/>
									</div>
								</div>

								<div class={p.formGrid}>
									<div class={p.field}>
										<label>Default TTL (s)</label>
										<Input
											type="number"
											modelValue={String(form.defaultTtl)}
											{...{ 'onUpdate:modelValue': (v: string) => (form.defaultTtl = Number(v)) }}
										/>
									</div>
									<div class={p.field}>
										<label>SOA Refresh (s)</label>
										<Input
											type="number"
											modelValue={String(form.soaRefresh)}
											{...{ 'onUpdate:modelValue': (v: string) => (form.soaRefresh = Number(v)) }}
										/>
									</div>
									<div class={p.field}>
										<label>SOA Retry (s)</label>
										<Input
											type="number"
											modelValue={String(form.soaRetry)}
											{...{ 'onUpdate:modelValue': (v: string) => (form.soaRetry = Number(v)) }}
										/>
									</div>
									<div class={p.field}>
										<label>SOA Expire (s)</label>
										<Input
											type="number"
											modelValue={String(form.soaExpire)}
											{...{ 'onUpdate:modelValue': (v: string) => (form.soaExpire = Number(v)) }}
										/>
									</div>
									<div class={p.field}>
										<label>SOA Minimum (s)</label>
										<Input
											type="number"
											modelValue={String(form.soaMinimum)}
											{...{ 'onUpdate:modelValue': (v: string) => (form.soaMinimum = Number(v)) }}
										/>
									</div>
								</div>

								<div class={p.formGrid}>
									<div class={p.field}>
										<label>{t('集群同步分组 (可选)', 'Cluster Sync Group')}</label>
										<Input
											class={p.mono}
											placeholder="default"
											modelValue={form.catalogGroup}
											{...{ 'onUpdate:modelValue': (v: string) => (form.catalogGroup = v) }}
										/>
									</div>
									<div class={p.field}>
										<div class={p.toggleRow} style={{ paddingTop: '20px' }}>
											<Switch
												modelValue={form.catalogEnabled}
												onChange={(v: boolean) => (form.catalogEnabled = v)}
											/>
											<span onClick={() => (form.catalogEnabled = !form.catalogEnabled)}>
												{t('自动同步到集群节点', 'Auto-sync across cluster nodes')}
											</span>
										</div>
									</div>
									<div class={p.field}>
										<div class={p.toggleRow} style={{ paddingTop: '20px' }}>
											<Switch
												modelValue={form.paused}
												onChange={(v: boolean) => (form.paused = v)}
											/>
											<span onClick={() => (form.paused = !form.paused)}>
												{t('暂停该域名的解析同步', 'Pause DNS updates for this domain')}
											</span>
										</div>
									</div>
								</div>
							</div>
						</div>
					</form>

					{/* Node Sync Statuses */}
					<div class={p.panel}>
						<div class={p.panelHeader}>
							<h2>{t('服务器同步状态', 'Server Sync Status')}</h2>
						</div>
						<div class={p.tableWrap}>
							<table class={p.table}>
								<thead>
									<tr>
										<th>{t('服务器', 'Server')}</th>
										<th>{t('状态', 'Status')}</th>
										<th>{t('当前版本', 'Served Serial')}</th>
										<th>{t('待提交版本', 'Commit Serial')}</th>
										<th>{t('错误信息', 'Last Error')}</th>
									</tr>
								</thead>
								<tbody>
									{zone.nodeStatuses.length === 0 ? (
										<tr>
											<td colspan={5} style={{ color: 'var(--cf-muted)', textAlign: 'center', padding: '20px' }}>
												{t('尚未连接任何服务器', 'No servers connected')}
											</td>
										</tr>
									) : (
										zone.nodeStatuses.map((ns) => (
											<tr key={ns.nodeId}>
												<td style={{ fontWeight: 600 }}>{ns.nodeName}</td>
												<td>
													<span class={ns.synced ? p.pillOk : ns.lastError ? p.pillErr : p.pillWarn}>
														{ns.state || (ns.synced ? 'ok' : 'pending')}
													</span>
												</td>
												<td class={p.mono}>{String(ns.servedSerial)}</td>
												<td class={p.mono}>{String(ns.commitSerial)}</td>
												<td style={{ color: 'var(--cf-danger)', fontSize: '12px' }}>{ns.lastError || '-'}</td>
											</tr>
										))
									)}
								</tbody>
							</table>
						</div>
					</div>
				</div>
			);
		};
	},
});
