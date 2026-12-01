/**
 * Deterministic in-memory mock fixture used ONLY when running outside Wails
 * (e.g., headless Obscura visual & interaction tests against Vite static dist).
 * In production Wails builds, window.go.app.App is always used exclusively.
 */

const SAMPLE_SVG_PREVIEW = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAUAAAAC0CAIAAABqhmJGAAADwklEQVR42u3dP2sTYRzA8V+OUkpBkBjFIWbJGCd3d19CJzt1cfG1uHTpVKe+BHd3J9cscRHFIAilFEGHQAk2f8xdcrnnuc9nCsEafO6+/q53yaXT648CSFNhCUDAgIABAYOAAQEDAgYEDAIGBAwIGAQMCBgQMCBgyN1BlR9+8OiZFYTqfv34UvcEVi9sS+maCvVCug0X6oV0Gy7UC+k27Cw0hMtIgICBqOs68AqfHv+ePXjxfc1LfH77cfbg+buXq/9k5/zJ7MGfN99sOYiIzqY3dl/7S/ZduvMWZnyX7ryFGd+lO0/GROvf1OEQGvwOvHL8Lnx+4fhd+PzC8bvieRAwIGAgoYCXnXO+//yyc873n192sspJLDCBIVxGCteBIWq/jLSrgAHXgQEBg4ABAQMCBkoEXPr+l8DW+yrqvIctsN2yiprvQw1ssami/nvJA9uq6WAvrwqEs9AgYEDAgIABAYOAAQEDAgYEDAIGIo9vJzzqDq1jPW6m4+p/ye3JmZVsjsOri6jztrLSTTdj6eaXcaHe5JRbefU2WemtU6i3DQ2rN9eGC/Vm37B6M27YWWiIFl1GMn7TGsLGb95D2AQGb+QABAwIGAQMCBgQMBA7+TTSCoNX7y3xpiYfXlsE9hywdCsunYxxCA0CNn73N4fBBAYBAwIGBAwIGAQMCBgQMAgYEDAgYEDAIGBAwICAQcCAgAEBAwIGAQMtDNgtUa0hJjAQ+7mx+2yAuDeq2UvCX61iXwSH0ICAQcCAgKnJ4dWFRch4ewkYTGAMYfaxpQRszyDhbSRg+wcJb53dvpHj+OFT22ZT1z+/7nQvuT05s8jZ/Mfa6fVHG/3AUXco3eZkfDMdW6twEgsQsPFrDTGBAQGDgAEBAwIGBAzhljok6XhwahGa43pyKWCkm/ZGKZ2xQ2j1kvDWEbD9g4S3kYDtGSS8pQQM4TJS1POJ1vBxQuPXEDaBIVwHXjtAfCbO8QsJv5HDvgjeSgkIGAQMCBgQMAgYCJeRot33RnXNjHwCbuFbOGb/ZBnjEBrwzQy+UQEBAwIGBAwIGAQMCBgQMAgYEDAgYEDAIGDANzOETwWDCQyEb2YwexGwfRocQgMCBgEDAgYEDAgYBAwIGBAwCHgTN9OxVWuI/9kW15NLC5WQTbeXCQwtO4Q2hFMZv4Zw3uO3/ATWcCr1ajjjeisdQms4lXo1nGu9EdHp9UcVX/uoO7QBmpzuP44Hp1Yyg3S3FjAQrgMDAgYBAwIGBAwIGAQMCBgQMAgYEDAgYEDAIGCg0f4CgUj9UAIPJTIAAAAASUVORK5CYII=';

const SAMPLE_SVG_PREVIEW_2 = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAUAAAAC0CAIAAABqhmJGAAAHdUlEQVR42u3dyXIb1xWA4QZ4SQoaIolOxV7ALkseqmwvZD9FVnmFDItEnqfkMWKXx/LwHF75USRbTjla2xIngCRkedEqmBZJESC7G31uf/9ChRIBNHDP+e+5py8a6F26+nYBICapKO4bBSAofUMAEBjAQpbQPYMA6IEBWEIDsIQGuiEwfwE9MAA9MAA9MKACA9ADA7CEBmAbCdADA9ADA9ADA5bQAAgMQA8MQA8M2AcG0OYlNJAtz33+0VF/uvnGuxm8wd5jL1wXZuTm7Wcfz37nm2++Q2AgnroZaGwbCew97WNVYGBh6oYuxb3HXvyX8CO2vZ9+Uu0T3nwrzC/+9f5IYETm2artLfkuiMN6YLC30WcmMIDpEvqlfxoFhCy/n3xa9yG+e/stFRgIaW9jRyEwULgeGFB+gxXhVPRcDww8khY74nJC4Dh/LaGBqnjm48+yPyKBgcJ3YgEoue87sQB9sCU0AAIDeXwrpR4YOHYFrQcG9MCW0AAIjKjceu/17I9oHxgost8EVoGB4L35n679wyggHFc//KKh9fP7r+mBAdRTgR+/9nejgIhc+fDLug/xw/uvFs5CAxHtar+9hQ9yACEv5FeBkUMR/ver4Z65WpbOP3FNHiAud7795vKf/1K1vdd9EgtorA5f76a9RVH0Hn/5bzIAeXDlg6+6o+4DgZ94hcDIh6f/e0KH//efkD+UTWB0XeOg6k4F/qt4I1+Tvz7a2xx+GZvAQOF6YACFT2IBcEE/InN/7+fe8mXjYAmNkPaW/5Y34NcJEYNfDhhbOtxXjVVghLN3lj9BD4yFq3tnRr37y5cMl7PQaJO9u3fmVb2/QuPfVWCg7eoefCCN9cCIZ2+Fz6AHBk4g3t1qZ4H+ykXbSEAT3KvO3odmhKWuauwkFpqyd+du3VPD0upFJ7GASOoePFCnNNYDo26p1pufL5ZW/6ACA8HUfejQXdDYNhJys3f/a2jDy1CBQV3V+Miz0Jn3wPfGG0tnLvCqsdFu87SSXyZkvg88GW9MsyrRuP6hbv/8klkapO7k04TG3bY3yzTody2fJuONQNnG3vpecx5pkOE+8GS8OfM0fJ5+dQ91hGp8XgUOmVKT8Wb0FGRvx99IPp+Fnow2TxO/NFCNax/qljscMQf6Umr6DPnlJXuzz4HUi98D7422qs3O5cE5otY6zu2foaLkQD96StWRVR3JVGPSfGoRuKGUihI/9nb8jScje+xRuryiNou1PAfi7QPvjbYXFMKz3cvd7QLtzoFg20h729uLzebls53QeIHj3P4ZrVU50JdV876G7JObvbPkwPrtG65GmoPdNmVVmeIr2VXjXerOwOin2+WN9ds3Lg6f1wMfm1WjNqf7ytlBLvaOyDmjulPu3r5xcfics9CBs6p8haE1pu4J1N3n8M3B2nBRCZAkVsc1Zu+J1f39fYYLSYAkq7qsMXtP4+1D9x+sDXe3Rw1Hv43fibW7NQ4a8sHa8DeNz51ptboxB7mF6h50uMnoJ4lVYcinNwZrw/KNtFNj9lar7iGTeFPRTxKrjpCX/99Cjalbk7oHQ9+Mxm3ZB97JRd0j7jMsimJ10RrvsLdOdQ8txVONa4p+K/aBd7Z28g55+ZDRT8Vgbbh6btUIZ6zuoQ6Xs2cdoU/sbbhHal5j9jas7tEO7xRFUW3oE3WbD3mpcVEUl558xghnqe5RDleucWLvAuN95//flzfqMJm9i1X3EQ5XqPFieuCdrV3xPmjypSevdmeEu6Duox3ep/FKpOuBdzZ3xfsIjW89KMhPXc11eDvl7SwOl7Pt6vmVANtIY+rOaPKPD0y+PKfJY/a2T92ZHN7cLYrizPwaJ/a2OeQ//3hrRo2p2+Y4zuLwNIhzadxQDzze3BPyU2pcFMXlp67EGl5xnNfhfRovt6ICU7dSk394yGTqRozjsQ6XkZ3F4dRBeyOG/FCTj00C6kZ3+NhSnDplbwbqHvp2umZyHnGcxeFjNa6lBx5vToS8+XfXBY2znILn0TjVXoHbZm/e6nanIGccxxlL8VSu/RqnXqUbwaONiZAzWRDrc7jUeHAhVV+B22NvZ9XNaWndtSDO5XDp2uBCSjmpy9s8CnKXl05zxWi0MangJNZo456QM1kcF+Jwim6vkOextBbHkzmcqKsgL9ZkcTyNwymivUKeh8nieHqHU2/+Hnh74xfqWlqLYxscTlHsFfI8CrI4Vutwoi6aMVkc63A4tdleIc9gaS2ItTo804+bba/fpy7mLciC2IDDibqo3GRBbGwdlNpjr6hnkFKC2HApTm2wV9RdMISTOXzIPvDWutgDMRxOC7GXt0AlDqeG7aUuUKFNqTF7qQsUdfzA99Z6j7pASIFrtZe6QN0VmLoAgakLhBaYukBIgakLhBSYukBIgakLhBSYukBIgakLxBOYt0BIgakLhBSYukBIgakLhBSYukBIgakLRGRpafnsZLRuIICI9A0BQGAABAZAYIDAAAgMgMAACAwQGACBARAYIDAAAgMgMAACAwQGQGAABAZAYIDAAAgMgMAAgQEQGEAj/Ar73on4RJnb9gAAAABJRU5ErkJggg==';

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
  let autoUpdateEnabled = true;
  let lastUpdateCheckAt = Math.floor(Date.now() / 1000);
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
      body: 'Uploaded the design review mockup and final Q3 report PDF.',
      attachments: [
        { id: 'a2', messageId: 105, fileName: 'Design_Review_Site.jpg', mimeType: 'image/jpeg', sizeBytes: 1258291, sha256: 'b'.repeat(64) },
        { id: 'a3', messageId: 105, fileName: 'Q3_Report_Final.pdf', mimeType: 'application/pdf', sizeBytes: 4718592, sha256: 'c'.repeat(64) },
      ],
    },
    {
      id: 109, conversationId: 'c-sarah', conversationTitle: 'Sarah Chen', senderName: 'You',
      sentAtMs: new Date(2026, 8, 18, 16, 40).getTime(), localDate: '2026-09-18', localHour: 16, isOutgoing: true,
      body: 'Here is the mountain ridge trail photo and the draft quarterly report notes.',
      attachments: [
        { id: 'a5', messageId: 109, fileName: 'Ridge_Trail_Sunset.png', mimeType: 'image/png', sizeBytes: 2410900, sha256: 'e'.repeat(64) },
        { id: 'a6', messageId: 109, fileName: 'Q3_Notes_Draft.md', mimeType: 'text/markdown', sizeBytes: 42800, sha256: 'f'.repeat(64) },
      ],
    },
    {
      id: 110, conversationId: 'c-sarah', conversationTitle: 'Sarah Chen', senderName: 'Sarah Chen',
      sentAtMs: new Date(2026, 6, 9, 13, 12).getTime(), localDate: '2026-07-09', localHour: 13, isOutgoing: false,
      body: 'Sent the mid-year infrastructure report and capacity spreadsheet for review.',
      attachments: [
        { id: 'a7', messageId: 110, fileName: 'MidYear_Capacity_Report.xlsx', mimeType: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', sizeBytes: 615200, sha256: '1'.repeat(64) },
      ],
    },
    {
      id: 111, conversationId: 'c-sarah', conversationTitle: 'Sarah Chen', senderName: 'Sarah Chen',
      sentAtMs: new Date(2026, 4, 21, 9, 30).getTime(), localDate: '2026-05-21', localHour: 9, isOutgoing: false,
      body: 'Spring architecture report is approved — archiving the PDF copy here.',
      attachments: [
        { id: 'a8', messageId: 111, fileName: 'Spring_Architecture_Report.pdf', mimeType: 'application/pdf', sizeBytes: 3145728, sha256: '2'.repeat(64) },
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
    {
      id: 112, conversationId: 'c-family', conversationTitle: 'Family Group', senderName: 'Elena Rostova',
      sentAtMs: new Date(2025, 5, 8, 19, 25).getTime(), localDate: '2025-06-08', localHour: 19, isOutgoing: false,
      body: 'Saved the property tax return 2025 receipt in the shared family folder.',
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
        appVersion: 'v0.1.3',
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
    async GetBlobPreviewDataURL(sha, mime) {
      if (String(mime).startsWith('image/')) {
        return sha === 'e'.repeat(64) ? SAMPLE_SVG_PREVIEW_2 : SAMPLE_SVG_PREVIEW;
      }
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
    async GetUpdateSettings() {
      return { autoUpdateEnabled, currentVersion: 'v0.1.3', lastUpdateCheckAt };
    },
    async SetAutoUpdateEnabled(enabled) {
      autoUpdateEnabled = Boolean(enabled);
      return { autoUpdateEnabled, currentVersion: 'v0.1.3', lastUpdateCheckAt };
    },
    async CheckForUpdates(force) {
      if (!force && !autoUpdateEnabled) {
        return { currentVersion: 'v0.1.3', latestVersion: '', updateAvailable: false, skippedReason: 'disabled', checkedAt: lastUpdateCheckAt };
      }
      lastUpdateCheckAt = Math.floor(Date.now() / 1000);
      return { currentVersion: 'v0.1.3', latestVersion: 'v0.1.3', updateAvailable: false, checkedAt: lastUpdateCheckAt };
    },
    async InstallUpdate() {},
  };
}
