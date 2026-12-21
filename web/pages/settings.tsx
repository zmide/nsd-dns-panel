import { computed, defineComponent, onMounted, reactive, ref, watch } from 'vue';
import { CheckCircle2, Cloud, Copy, KeyRound, RefreshCw, Save, ShieldCheck, ShieldOff } from '@lucide/vue';
import { Button } from '@/components/ui/button';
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
			proxyIpv4Text: '',
			proxyIpv6Text: '',
			proxyCnameTarget: '',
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
			form.proxyIpv4Text = z.proxyIpv4Pool.join(', ');
			form.proxyIpv6Text = z.proxyIpv6Pool.join(', ');
			form.proxyCnameTarget = z.proxyCnameTarget || '';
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
						proxyIpv4Pool: parseList(form.proxyIpv4Text),
						proxyIpv6Pool: parseList(form.proxyIpv6Text),
						proxyCnameTarget: form.proxyCnameTarget.trim(),
						catalogEnabled: form.catalogEnabled,
						catalogGroup: form.catalogGroup.trim(),
						nameservers: parseList(form.nameserversText),
					},
					$select: SELECT.zoneDetail,
				});
				notify(t('DNS 设置已保存并同步到 NSD', 'DNS settings saved and synced to NSD'));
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
				notify(t('DNSSEC 已启用（ECDSAP256SHA256），请将 DS 记录配置到域名注册商', 'DNSSEC enabled (ECDSAP256SHA256)'));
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
				notify(t('ZSK 密钥轮换完成并已重新签名同步 NSD', 'ZSK rolled over and zone re-signed'));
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
				notify(t('DNSSEC 已关闭并恢复未签名区', 'DNSSEC disabled'));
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
									'管理纯 Go ECDSA DNSSEC 签名、小黄云代理池、CNAME Flattening 与 SOA / RFC 9432 Catalog Zone v2。',
									'Configure pure-Go DNSSEC signing, Edge Proxy Pool, CNAME Flattening, SOA timers & RFC 9432 Catalog Zone v2.',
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
											'内置 ECDSAP256SHA256 (Algorithm 13) KSK/ZSK 离线签名与 NSEC 链，直接向 NSD 分发已签名权威区。',
											'Pure-Go ECDSAP256SHA256 (Alg 13) KSK/ZSK signing with NSEC chain pushed directly to NSD.',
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
									<Cloud size={18} style={{ color: 'var(--cf-orange)' }} />
									<div>
										<h2>{t('小黄云代理池与 CNAME 扁平化', 'Edge Proxy Pool & CNAME Flattening')}</h2>
										<p class={p.subtitle}>
											{t(
												'配置记录开启「已代理 (小黄云)」时权威返回的边缘 IP 池，以及根域名 @ CNAME 自动扁平化策略。',
												'Configure the Edge IP pool returned for Proxied (Orange Cloud) records and CNAME Flattening behavior.',
											)}
										</p>
									</div>
								</div>
							</div>
							<div class={p.panelBody}>
								<div class={p.formGrid}>
									<div class={p.field}>
										<label>{t('Edge Proxy IPv4 池 (逗号分隔)', 'Edge Proxy IPv4 Pool')}</label>
										<input
											class={[p.input, p.mono]}
											placeholder="198.51.100.77, 198.51.100.78"
											value={form.proxyIpv4Text}
											onInput={(e) => (form.proxyIpv4Text = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('Edge Proxy IPv6 池 (可选)', 'Edge Proxy IPv6 Pool')}</label>
										<input
											class={[p.input, p.mono]}
											placeholder="2001:db8::77"
											value={form.proxyIpv6Text}
											onInput={(e) => (form.proxyIpv6Text = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('Edge Proxy CNAME 目标 (可选)', 'Edge Proxy CNAME Target')}</label>
										<input
											class={[p.input, p.mono]}
											placeholder="edge.cdn.example.net"
											value={form.proxyCnameTarget}
											onInput={(e) => (form.proxyCnameTarget = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('CNAME 扁平化模式', 'CNAME Flattening Mode')}</label>
										<select
											class={p.select}
											value={form.flattenMode}
											onChange={(e) => (form.flattenMode = (e.target as HTMLSelectElement).value)}
										>
											<option value="apex">{t('仅扁平化根域名 @ (apex)', 'Flatten at apex (default)')}</option>
											<option value="all">{t('扁平化所有 CNAME (all)', 'Flatten all CNAMEs')}</option>
											<option value="disabled">{t('关闭 (严格遵循 RFC 1034)', 'Disabled (strict RFC 1034)')}</option>
										</select>
									</div>
								</div>
							</div>
						</div>

						<div class={p.panel}>
							<div class={p.panelHeader}>
								<div>
									<h2>{t('SOA 参数、权威 NS 与 Catalog Zone v2', 'SOA, Nameservers & RFC 9432 Catalog Zone v2')}</h2>
									<p class={p.subtitle}>
										{t(
											'配置 NSD 同步 Pattern、SOA 定时器以及是否纳入 RFC 9432 Catalog Zone 自动集群分发。',
											'Tune NSD pattern, SOA timers, authoritative NS set, and RFC 9432 Catalog Zone v2 membership.',
										)}
									</p>
								</div>
								<Button type="submit" size="sm" loading={savingSettings.value}>
									<Save size={14} />
									{t('保存并同步 NSD', 'Save Settings')}
								</Button>
							</div>
							<div class={p.panelBody}>
								<div class={p.formGrid}>
									<div class={p.field}>
										<label>{t('NSD Pattern', 'NSD Pattern')}</label>
										<input
											class={[p.input, p.mono]}
											value={form.pattern}
											onInput={(e) => (form.pattern = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('主 NS (SOA MNAME)', 'Primary NS (MNAME)')}</label>
										<input
											class={[p.input, p.mono]}
											value={form.primaryNs}
											onInput={(e) => (form.primaryNs = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('管理员邮箱 (SOA RNAME)', 'Admin Email (RNAME)')}</label>
										<input
											class={[p.input, p.mono]}
											value={form.adminEmail}
											onInput={(e) => (form.adminEmail = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('权威 NS 列表 (逗号分隔)', 'Nameservers')}</label>
										<input
											class={[p.input, p.mono]}
											value={form.nameserversText}
											onInput={(e) => (form.nameserversText = (e.target as HTMLInputElement).value)}
										/>
									</div>
								</div>

								<div class={p.formGrid}>
									<div class={p.field}>
										<label>Default TTL (s)</label>
										<input
											type="number"
											class={p.input}
											value={form.defaultTtl}
											onInput={(e) => (form.defaultTtl = Number((e.target as HTMLInputElement).value))}
										/>
									</div>
									<div class={p.field}>
										<label>SOA Refresh (s)</label>
										<input
											type="number"
											class={p.input}
											value={form.soaRefresh}
											onInput={(e) => (form.soaRefresh = Number((e.target as HTMLInputElement).value))}
										/>
									</div>
									<div class={p.field}>
										<label>SOA Retry (s)</label>
										<input
											type="number"
											class={p.input}
											value={form.soaRetry}
											onInput={(e) => (form.soaRetry = Number((e.target as HTMLInputElement).value))}
										/>
									</div>
									<div class={p.field}>
										<label>SOA Expire (s)</label>
										<input
											type="number"
											class={p.input}
											value={form.soaExpire}
											onInput={(e) => (form.soaExpire = Number((e.target as HTMLInputElement).value))}
										/>
									</div>
									<div class={p.field}>
										<label>SOA Minimum (s)</label>
										<input
											type="number"
											class={p.input}
											value={form.soaMinimum}
											onInput={(e) => (form.soaMinimum = Number((e.target as HTMLInputElement).value))}
										/>
									</div>
								</div>

								<div class={p.formGrid}>
									<div class={p.field}>
										<label>{t('Catalog Zone 分组 (group.property)', 'Catalog Group Property')}</label>
										<input
											class={[p.input, p.mono]}
											placeholder="default"
											value={form.catalogGroup}
											onInput={(e) => (form.catalogGroup = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label style={{ display: 'flex', alignItems: 'center', gap: '8px', cursor: 'pointer', paddingTop: '20px' }}>
											<input
												type="checkbox"
												checked={form.catalogEnabled}
												onChange={(e) => (form.catalogEnabled = (e.target as HTMLInputElement).checked)}
											/>
											{t('加入 RFC 9432 Catalog Zone v2 自动分发', 'Include in RFC 9432 Catalog Zone v2')}
										</label>
									</div>
									<div class={p.field}>
										<label style={{ display: 'flex', alignItems: 'center', gap: '8px', cursor: 'pointer', paddingTop: '20px' }}>
											<input
												type="checkbox"
												checked={form.paused}
												onChange={(e) => (form.paused = (e.target as HTMLInputElement).checked)}
											/>
											{t('暂停向 NSD 推送此域名', 'Pause NSD synchronization')}
										</label>
									</div>
								</div>
							</div>
						</div>
					</form>

					{/* Node Sync Statuses */}
					<div class={p.panel}>
						<div class={p.panelHeader}>
							<h2>{t('各 NSD 节点权威同步状态', 'Per-Node NSD Sync Status')}</h2>
						</div>
						<div class={p.tableWrap}>
							<table class={p.table}>
								<thead>
									<tr>
										<th>{t('节点', 'Node')}</th>
										<th>{t('状态', 'State')}</th>
										<th>Served Serial</th>
										<th>Commit Serial</th>
										<th>{t('错误信息', 'Last Error')}</th>
									</tr>
								</thead>
								<tbody>
									{zone.nodeStatuses.length === 0 ? (
										<tr>
											<td colspan={5} style={{ color: 'var(--cf-muted)', textAlign: 'center', padding: '20px' }}>
												{t('尚未关联 NSD 节点', 'No NSD nodes attached')}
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
