/**
 * Deterministic in-memory mock fixture used ONLY when running outside Wails
 * (e.g., headless Obscura visual & interaction tests against Vite static dist).
 * In production Wails builds, window.go.app.App is always used exclusively.
 */

const SAMPLE_SVG_PREVIEW =
  'data:image/svg+xml;base64,' +
  btoa('<svg xmlns="http://www.w3.org/2000/svg" width="320" height="180" viewBox="0 0 320 180"><rect width="320" height="180" fill="#182233"/><rect x="20" y="24" width="280" height="22" rx="4" fill="#25344D"/><rect x="20" y="58" width="130" height="96" rx="6" fill="#1F3B66"/><rect x="164" y="58" width="136" height="44" rx="6" fill="#0E7490"/><rect x="164" y="110" width="136" height="44" rx="6" fill="#3A76F0"/></svg>');

function makeMockHeatmapDays(year, seedOffset) {
  const days = {};
  const start = new Date(Date.UTC(year, 0, 1));
  const end = new Date(Date.UTC(year, 11, 31));
  let idx = 0;
  for (let d = new Date(start); d <= end; d.setUTCDate(d.getUTCDate() + 1)) {
    const iso = d.toISOString().slice(0, 10);
    const wave = Math.sin((idx + seedOffset) / 14) + Math.cos((idx * 3 + seedOffset) / 29);
    const val = Math.max(0, Math.round((wave + 0.85) * 14));
    if (val > 0) days[iso] = val;
    idx += 1;
  }
  days[`${year}-10-14`] = 84;
  return days;
}

export function createMockIPC() {
  let unlocked = false;
  let activeVaultDir = '/Users/demo/Library/Application Support/Cuimhne/personal-archive';
  let vaults = [
    {
      vaultId: '01JDEMOARCHIVE000000000001',
      name: 'Personal Archive (cuimhne.db)',
      dir: activeVaultDir,
      keyMode: 'passphrase',
      messageCountHint: 56156,
    },
  ];
  let sources = [
    {
      id: 'src-mac',
      label: 'MacBook Pro',
      sourceType: 'signal_desktop',
      osPlatform: 'macos',
      lastSyncedAt: Date.now() - 120000,
      messageCount: 36751,
    },
    {
      id: 'src-linux',
      label: 'Old Linux Desktop',
      sourceType: 'imported_archive',
      osPlatform: 'linux',
      lastSyncedAt: Date.now() - 86400000 * 14,
      messageCount: 19405,
    },
  ];

  const conversations = [
    { id: 'c-sarah', contactId: 'ct-sarah', title: 'Sarah Chen', isGroup: false, messageCount: 14208, firstMsgAt: 1704153600000, lastMsgAt: 1791973080000 },
    { id: 'c-marcus', contactId: 'ct-marcus', title: 'Marcus Vance', isGroup: false, messageCount: 8412, firstMsgAt: 1704153600000, lastMsgAt: 1791800000000 },
    { id: 'c-family', contactId: 'ct-family', title: 'Family Group', isGroup: true, messageCount: 22541, firstMsgAt: 1704153600000, lastMsgAt: 1791900000000 },
    { id: 'c-elena', contactId: 'ct-elena', title: 'Elena Rostova', isGroup: false, messageCount: 6103, firstMsgAt: 1704153600000, lastMsgAt: 1791700000000 },
    { id: 'c-david', contactId: 'ct-david', title: 'David Kim', isGroup: false, messageCount: 4892, firstMsgAt: 1704153600000, lastMsgAt: 1791600000000 },
  ];

  const messages = [
    {
      id: 101, conversationId: 'c-sarah', conversationTitle: 'Sarah Chen', senderName: 'Sarah Chen',
      sentAtMs: new Date(2026, 9, 14, 10, 14).getTime(), localDate: '2026-10-14', localHour: 10, isOutgoing: false,
      body: 'Hey, are we still on for the data review? Also check https://signal.org/docs/archive',
    },
    {
      id: 102, conversationId: 'c-sarah', conversationTitle: 'Sarah Chen', senderName: 'You',
      sentAtMs: new Date(2026, 9, 14, 10, 15).getTime(), localDate: '2026-10-14', localHour: 10, isOutgoing: true,
      body: 'Yeah, in about 30 minutes. Just finishing up the report.',
    },
    {
      id: 103, conversationId: 'c-sarah', conversationTitle: 'Sarah Chen', senderName: 'Sarah Chen',
      sentAtMs: new Date(2026, 9, 14, 10, 17).getTime(), localDate: '2026-10-14', localHour: 10, isOutgoing: false,
      body: "Perfect. I'll bring the updated spreadsheets.",
      attachments: [
        { id: 'a1', messageId: 103, fileName: 'Q4_Data_Report.xlsx', mimeType: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', sizeBytes: 870400, sha256: 'a'.repeat(64) },
      ],
    },
    {
      id: 104, conversationId: 'c-sarah', conversationTitle: 'Sarah Chen', senderName: 'You',
      sentAtMs: new Date(2026, 9, 14, 10, 18).getTime(), localDate: '2026-10-14', localHour: 10, isOutgoing: true,
      body: 'Sounds good, see you in the conference room.',
    },
    {
      id: 105, conversationId: 'c-sarah', conversationTitle: 'Sarah Chen', senderName: 'Sarah Chen',
      sentAtMs: new Date(2026, 9, 24, 14, 5).getTime(), localDate: '2026-10-24', localHour: 14, isOutgoing: false,
      body: 'Uploaded the design review mockup and final Q3 PDF.',
      attachments: [
        { id: 'a2', messageId: 105, fileName: 'Design_Review_Site.jpg', mimeType: 'image/jpeg', sizeBytes: 1258291, sha256: 'b'.repeat(64) },
        { id: 'a3', messageId: 105, fileName: 'Q3_Report_Final.pdf', mimeType: 'application/pdf', sizeBytes: 4718592, sha256: 'c'.repeat(64) },
      ],
    },
    {
      id: 106, conversationId: 'c-sarah', conversationTitle: 'Sarah Chen', senderName: 'Sarah Chen',
      sentAtMs: new Date(2025, 2, 14, 11, 20).getTime(), localDate: '2025-03-14', localHour: 11, isOutgoing: false,
      body: "I've attached the final tax return 2025 PDF for your review, let me know if anything looks off.",
      attachments: [
        { id: 'a4', messageId: 106, fileName: 'tax_return_2025.pdf', mimeType: 'application/pdf', sizeBytes: 1887436, sha256: 'd'.repeat(64) },
      ],
    },
    {
      id: 107, conversationId: 'c-david', conversationTitle: 'David Kim', senderName: 'David Kim',
      sentAtMs: new Date(2025, 3, 2, 9, 45).getTime(), localDate: '2025-04-02', localHour: 9, isOutgoing: false,
      body: 'We need to cross-reference our expenses for the tax return 2025 filing.',
    },
    {
      id: 108, conversationId: 'c-marcus', conversationTitle: 'Marcus Vance', senderName: 'Marcus Vance',
      sentAtMs: new Date(2025, 9, 12, 16, 10).getTime(), localDate: '2025-10-12', localHour: 16, isOutgoing: false,
      body: 'Confirmed: the tax return 2025 is submitted and receipt archived.',
    },
  ];

  const heatmaps = {
    'c-sarah:2026': makeMockHeatmapDays(2026, 3),
    'c-sarah:2025': makeMockHeatmapDays(2025, 11),
    'c-sarah:2024': makeMockHeatmapDays(2024, 19),
    ':2026': makeMockHeatmapDays(2026, 7),
    ':2025': makeMockHeatmapDays(2025, 15),
    ':2024': makeMockHeatmapDays(2024, 23),
  };

  const listeners = new Map();

  return {
    isMock: true,
    onEvent(name, fn) {
      listeners.set(name, fn);
      return () => listeners.delete(name);
    },
    async GetVaultStatus() {
      const v = vaults.find((x) => x.dir === activeVaultDir) || vaults[0];
      return {
        unlocked,
        dataRoot: '/Users/demo/Library/Application Support/Cuimhne',
        vaultDir: unlocked && v ? v.dir : '',
        vaultId: unlocked && v ? v.vaultId : '',
        vaultName: unlocked && v ? v.name : '',
        keyMode: unlocked && v ? v.keyMode : '',
        messageCount: unlocked && v ? v.messageCountHint : 0,
        appVersion: '1.0.0',
      };
    },
    async ListVaults() {
      return [...vaults];
    },
    async CreateVault(name, dir, passphrase) {
      const newDir = dir || `/Users/demo/Library/Application Support/Cuimhne/${name.toLowerCase().replace(/\s+/g, '-')}`;
      const rec = {
        vaultId: '01JNEW' + String(Date.now()),
        name: name || 'Personal Archive',
        dir: newDir,
        keyMode: passphrase ? 'passphrase' : 'keyring',
        messageCountHint: 0,
      };
      vaults = [...vaults, rec];
      activeVaultDir = newDir;
      unlocked = true;
      return this.GetVaultStatus();
    },
    async UnlockVault(dir, passphrase) {
      const v = vaults.find((x) => x.dir === dir);
      if (!v) throw new Error('Vault not found');
      if (v.keyMode === 'passphrase' && passphrase === 'wrong') {
        throw new Error('invalid passphrase or key');
      }
      activeVaultDir = v.dir;
      unlocked = true;
      return this.GetVaultStatus();
    },
    async LockVault() {
      unlocked = false;
    },
    async DeleteVault(dir) {
      vaults = vaults.filter((x) => x.dir !== dir);
      if (activeVaultDir === dir) unlocked = false;
    },
    async ListConversations(filter) {
      const q = String(filter || '').toLowerCase();
      return conversations.filter((c) => !q || c.title.toLowerCase().includes(q));
    },
    async GetYears() {
      return [2024, 2025, 2026];
    },
    async GetHeatmap(convId, year) {
      const key = `${convId || ''}:${year}`;
      const days = heatmaps[key] || makeMockHeatmapDays(year, (convId || '').length * 5);
      const dayChars = {};
      for (const [d, c] of Object.entries(days)) {
        dayChars[d] = c * 72;
      }
      if (days[`${year}-10-14`]) {
        dayChars[`${year}-10-14`] = 6400;
      }
      const vals = Object.values(days);
      const charVals = Object.values(dayChars);
      return {
        conversationId: convId || '',
        year,
        days,
        dayChars,
        totalMessages: vals.reduce((a, b) => a + b, 0),
        totalChars: charVals.reduce((a, b) => a + b, 0),
        maxDayCount: Math.max(0, ...vals),
        maxDayChars: Math.max(0, ...charVals),
      };
    },
    async GetLatestActiveDate() {
      return '2026-10-14';
    },
    async GetDayTranscript(convId, localDate) {
      const dayMsgs = messages.filter((m) => (!convId || m.conversationId === convId) && m.localDate === localDate);
      const hourly = new Array(24).fill(0);
      if (localDate === '2026-10-14') {
        [1, 2, 4, 6, 8, 9, 10, 12, 16, 20, 32, 24, 14, 16, 12, 9, 7, 5, 4, 3, 2, 2, 1, 1].forEach((n, i) => {
          hourly[i] = n;
        });
      } else {
        for (const m of dayMsgs) hourly[m.localHour] += 1;
      }
      return {
        conversationId: convId,
        localDate,
        totalDayMessages: localDate === '2026-10-14' ? 84 : dayMsgs.length,
        hourlyCounts: hourly,
        messages: dayMsgs,
      };
    },
    async GetRangeTranscript(convId, startDate, endDate, limit = 500, offset = 0) {
      const a = startDate <= endDate ? startDate : endDate;
      const b = startDate <= endDate ? endDate : startDate;
      const rangeMsgs = messages
        .filter((m) => (!convId || m.conversationId === convId) && m.localDate >= a && m.localDate <= b)
        .sort((x, y) => x.sentAtMs - y.sentAtMs);
      const hourly = new Array(24).fill(0);
      for (const m of rangeMsgs) hourly[m.localHour] += 1;
      return {
        conversationId: convId,
        localDate: a,
        endDate: a === b ? '' : b,
        totalDayMessages: rangeMsgs.length,
        hourlyCounts: hourly,
        messages: rangeMsgs.slice(offset, offset + limit),
      };
    },
    async GetMessageContext(msgId) {
      const found = messages.find((m) => m.id === msgId) || messages[0];
      const tr = await this.GetDayTranscript(found.conversationId, found.localDate);
      return { ...tr, anchorMessageId: found.id };
    },
    async Search(req) {
      const raw = String(req.query || '').toLowerCase();
      const tokens = raw.split(/\s+/).filter(Boolean);
      const hasFile = req.hasFile || tokens.includes('has:file');
      const hasLink = req.hasLink || tokens.includes('has:link');
      const fromMe = req.fromMe || tokens.includes('from:me');
      const terms = tokens.filter((t) => !t.startsWith('has:') && !t.startsWith('from:'));

      const hits = messages
        .filter((m) => {
          if (req.conversationId && m.conversationId !== req.conversationId) return false;
          if (hasFile && (!m.attachments || m.attachments.length === 0)) return false;
          if (hasLink && !/https?:\/\//i.test(m.body)) return false;
          if (fromMe && !m.isOutgoing) return false;
          if (req.startDate && m.localDate < req.startDate) return false;
          if (req.endDate && m.localDate > req.endDate) return false;
          if (terms.length > 0) {
            const hay = (m.body + ' ' + (m.attachments || []).map((a) => a.fileName).join(' ')).toLowerCase();
            return terms.every((t) => hay.includes(t));
          }
          return true;
        })
        .map((m) => ({
          messageId: m.id,
          conversationId: m.conversationId,
          conversationTitle: m.conversationTitle,
          senderName: m.senderName,
          sentAtMs: m.sentAtMs,
          localDate: m.localDate,
          isOutgoing: m.isOutgoing,
          body: m.body,
          attachments: m.attachments || [],
        }));

      const hitMap = {};
      const contacts = new Set();
      for (const h of hits) {
        hitMap[h.localDate] = (hitMap[h.localDate] || 0) + 1;
        contacts.add(h.conversationId);
      }
      return {
        query: req.query,
        terms,
        hitMap,
        totalMatches: hits.length,
        matchDays: Object.keys(hitMap).length,
        matchContacts: contacts.size,
        hits,
      };
    },
    async ListMedia(req) {
      const out = [];
      for (const m of messages) {
        if (req.conversationId && m.conversationId !== req.conversationId) continue;
        if (req.startDate && m.localDate < req.startDate) continue;
        if (req.endDate && m.localDate > req.endDate) continue;
        for (const a of m.attachments || []) {
          out.push({
            ...a,
            conversationId: m.conversationId,
            conversationTitle: m.conversationTitle,
            senderName: m.senderName,
            sentAtMs: m.sentAtMs,
            localDate: m.localDate,
            yearMonth: m.localDate.slice(0, 7),
          });
        }
      }
      return out;
    },
    async ListLinks(req) {
      const out = [];
      for (const m of messages) {
        if (req.conversationId && m.conversationId !== req.conversationId) continue;
        if (req.startDate && m.localDate < req.startDate) continue;
        if (req.endDate && m.localDate > req.endDate) continue;
        const urls = m.body.match(/https?:\/\/\S+/g) || [];
        for (const u of urls) {
          out.push({
            messageId: m.id,
            conversationId: m.conversationId,
            conversationTitle: m.conversationTitle,
            senderName: m.senderName,
            sentAtMs: m.sentAtMs,
            localDate: m.localDate,
            yearMonth: m.localDate.slice(0, 7),
            url: u,
            snippet: m.body,
          });
        }
      }
      return out;
    },
    async GetBlobPreviewDataURL(_sha, mime) {
      if (String(mime).startsWith('image/')) return SAMPLE_SVG_PREVIEW;
      throw new Error('unsupported preview');
    },
    async DetectLocalSignal() {
      return {
        detectedPath: '~/Library/Application Support/Signal',
        found: true,
        keychainStatus: 'unlocked',
        osPlatform: 'macos',
      };
    },
    async ListSources() {
      return [...sources];
    },
    async SyncLocalSignal() {
      const cb = listeners.get('cuimhne:sync-progress');
      if (cb) cb({ stage: 'Sync complete', percent: 100, messagesImported: 0 });
      return { sourceId: 'src-mac', label: 'MacBook Pro', messagesScanned: 120, messagesInserted: 0, messagesSkipped: 120, blobsStored: 0 };
    },
    async ImportArchive(path, label) {
      const rec = { id: 'src-imp-' + Date.now(), label: label || path, sourceType: 'imported_archive', osPlatform: 'windows', lastSyncedAt: Date.now(), messageCount: 42 };
      sources = [rec, ...sources];
      return { sourceId: rec.id, label: rec.label, messagesScanned: 42, messagesInserted: 42, messagesSkipped: 0, blobsStored: 3 };
    },
    async DeleteSource(sourceId) {
      sources = sources.filter((s) => s.id !== sourceId);
      return 1;
    },
    async RebuildIndexes() {},
    async EstimateExport(req) {
      const filtered = messages.filter((m) => !req.conversationId || m.conversationId === req.conversationId);
      let attCount = 0;
      let attBytes = 0;
      for (const m of filtered) {
        for (const a of m.attachments || []) {
          attCount += 1;
          attBytes += a.sizeBytes;
        }
      }
      return { messageCount: filtered.length, attachmentCount: attCount, attachmentSizeBytes: attBytes };
    },
    async ExportArchive(req) {
      return {
        outputPath: `${req.destinationDir}/cuimhne-export.${req.format === 'cuimhne' ? 'cuimhne' : req.format}`,
        format: req.format,
        messageCount: 8,
        attachmentCount: req.includeAttachments ? 4 : 0,
        totalBytesWritten: 4096,
      };
    },
    async PickDirectory() {
      return '/Users/demo/Documents/Cuimhne-Exports';
    },
    async PickArchiveFile() {
      return '/Users/demo/Downloads/archive-backup.cuimhne';
    },
  };
}
