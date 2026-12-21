import { defineComponent, onMounted, ref } from 'vue';
import { CheckCircle2, Play, Radio, X, XCircle } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import { client, errorMessage, notify, SELECT, t, type LookupResult } from '@/lib/api';
import p from '@/styles/pages.module.scss';

export default defineComponent({
	name: 'LookupDrawer',
	props: {
		zoneId: { type: String, required: true },
		initialFqdn: { type: String, required: true },
		initialType: { type: String, default: 'A' },
	},
	emits: ['close'],
	setup(props, { emit }) {
		const fqdn = ref(props.initialFqdn);
		const recordType = ref(props.initialType || 'A');
		const loading = ref(false);
		const results = ref<LookupResult[]>([]);

		async function runLookup() {
			loading.value = true;
			try {
				results.value = (await client.lookupRecord({
					zoneId: props.zoneId,
					fqdn: fqdn.value,
					recordType: recordType.value,
					nodeId: null,
					$select: SELECT.lookupResult,
				})) as unknown as LookupResult[];
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				loading.value = false;
			}
		}

		onMounted(() => void runLookup());

		return () => (
			<div class={p.drawerBackdrop} onClick={(e) => e.target === e.currentTarget && emit('close')}>
				<div class={p.drawerCard}>
					<div class={p.panelHeader}>
						<div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
							<Radio size={17} />
							<h2>{t('实时权威 DNS 拨测 (dig)', 'Live Authoritative Lookup (dig)')}</h2>
						</div>
						<button class={p.iconBtn} onClick={() => emit('close')} aria-label="Close">
							<X size={16} />
						</button>
					</div>

					<div class={p.panelBody}>
						<div style={{ display: 'flex', gap: '8px' }}>
							<input
								class={[p.input, p.mono]}
								value={fqdn.value}
								onInput={(e) => (fqdn.value = (e.target as HTMLInputElement).value)}
							/>
							<select
								class={p.select}
								value={recordType.value}
								onChange={(e) => (recordType.value = (e.target as HTMLSelectElement).value)}
							>
								{['A', 'AAAA', 'CNAME', 'TXT', 'MX', 'NS', 'SOA', 'SRV', 'CAA', 'DNSKEY', 'RRSIG'].map((rt) => (
									<option key={rt} value={rt}>
										{rt}
									</option>
								))}
							</select>
							<Button size="sm" onClick={runLookup} disabled={loading.value}>
								<Play size={14} />
								{t('拨测', 'Query')}
							</Button>
						</div>

						{results.value.map((r) => (
							<div key={r.nodeId} class={p.panel}>
								<div class={p.panelHeader}>
									<div>
										<strong>{r.nodeName}</strong>
										<span class={p.mono} style={{ marginLeft: '8px', color: 'var(--cf-muted)' }}>
											@{r.serverAddr}
										</span>
									</div>
									{r.error ? (
										<span class={p.pillErr}>
											<XCircle size={13} />
											ERROR
										</span>
									) : (
										<span class={r.matched ? p.pillOk : p.pillWarn}>
											<CheckCircle2 size={13} />
											{r.rcode} {r.authoritative ? '· AA' : ''} · {String(r.rttMs)}ms
										</span>
									)}
								</div>
								<div class={p.panelBody}>
									{r.error ? (
										<div style={{ color: 'var(--cf-danger)', fontSize: '12.5px' }}>{r.error}</div>
									) : r.answers.length === 0 ? (
										<div style={{ color: 'var(--cf-muted)', fontSize: '12.5px' }}>
											{t('无应答记录 (NOERROR/NODATA 或 NXDOMAIN)', 'No answer records returned')}
										</div>
									) : (
										r.answers.map((a, i) => (
											<div key={i} class={p.codeBox}>
												<span>
													{a.name} {String(a.ttl)} IN <strong>{a.recordType}</strong> {a.value}
												</span>
											</div>
										))
									)}
								</div>
							</div>
						))}
					</div>
				</div>
			</div>
		);
	},
});
