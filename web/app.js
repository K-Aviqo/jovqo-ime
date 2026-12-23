(() => {
  'use strict';

  const state = {
    lang: 'zh-CN',
    cfg: null,
    stats: {},
    shuangpinSchemes: {},
    cloudPacks: [],
    cloudOutboundCalls: 0,
    emojiCategories: [],
    activeEmojiCat: 'recent',
    privacyReport: null,
    autostart: null,
    platform: {},
    version: '',
    ota: null,
    otaProgress: null,
    otaPollTimer: null,
    otaPollGen: 0,
    otaPollInFlight: false,
    otaBusy: false,
    otaSawActive: false,
    otaCancelling: false,
    otaLastSeq: 0,
    otaRenderKey: '',
    otaLastStage: null,

    // Live Sandbox IME session
    rawBuf: '',
    displayCode: '',
    correctedTo: '',
    candidates: [],
    page: 0,
    selected: 0,
    lastCommitted: '',
    lastLatencyMs: 0,
    shiftOnly: false,

    // Handwriting session
    hwStrokes: [],
    hwDrawing: false,
    hwCurrent: [],
    hwLastRes: null,

    // Voice session
    recognition: null,
    voiceListening: false,
  };

  const $ = (id) => document.getElementById(id);

  function t(key) {
    const dict = (window.JOVQO_I18N && window.JOVQO_I18N[state.lang]) || window.JOVQO_I18N['zh-CN'];
    return dict[key] !== undefined ? dict[key] : key;
  }

  function applyI18nDOM() {
    document.documentElement.lang = state.lang;
    document.title = t('page_title');

    document.querySelectorAll('[data-i18n]').forEach((el) => {
      const k = el.getAttribute('data-i18n');
      if (k) el.textContent = t(k);
    });
    document.querySelectorAll('[data-i18n-placeholder]').forEach((el) => {
      const k = el.getAttribute('data-i18n-placeholder');
      if (k) el.setAttribute('placeholder', t(k));
    });
    const langBtn = $('btnUiLang');
    if (langBtn) langBtn.title = t('ui_lang_title');
  }

  async function api(path, method = 'GET', body = null) {
    const opts = { method, headers: {} };
    if (body !== null) {
      opts.headers['Content-Type'] = 'application/json';
      opts.body = JSON.stringify(body);
    }
    const resp = await fetch(path, opts);
    const data = await resp.json();
    if (!resp.ok) {
      const err = new Error(data.error || `HTTP ${resp.status}`);
      err.status = resp.status;
      err.data = data; // carries e.g. the authoritative OTA progress snapshot
      throw err;
    }
    return data;
  }

  function toast(msg) {
    const host = $('toastHost');
    const el = document.createElement('div');
    el.className = 'toast';
    el.textContent = msg;
    host.appendChild(el);
    setTimeout(() => el.remove(), 3000);
  }

  function escapeHtml(s) {
    return String(s)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  // ==================== BOOTSTRAP & NAVIGATION ====================
  async function init() {
    try {
      const data = await api('/api/bootstrap');
      state.cfg = data.config;
      state.lang = (state.cfg && state.cfg.language === 'en') ? 'en' : 'zh-CN';
      state.stats = data.stats || {};
      state.shuangpinSchemes = data.shuangpin_schemes || {};
      state.cloudPacks = data.cloud_packs || [];
      state.cloudOutboundCalls = data.cloud_outbound_calls || 0;
      state.emojiCategories = data.emoji_categories || [];
      state.privacyReport = data.privacy_report || {};
      state.autostart = data.autostart || {};
      state.version = data.version || '';
      state.platform = data.platform || {};

      applyThemeToDOM(state.cfg.theme);
      applyI18nDOM();
      syncAllUI();
      bindEvents();
      resumeOTAProgressIfActive(); // reopening the page mid-update must show the card again
      initHandwritingCanvas();
      handleHashNavigation();
      refreshClipboard();
    } catch (err) {
      toast('Init failed: ' + err.message);
    }
  }

  function switchTab(tabId) {
    document.querySelectorAll('.nav-item').forEach((b) => {
      b.classList.toggle('active', b.dataset.tab === tabId);
    });
    document.querySelectorAll('.tab-pane').forEach((p) => {
      p.classList.toggle('active', p.id === 'tab-' + tabId);
    });
    if (tabId === 'clipboard') refreshClipboard();
    if (tabId === 'themeprivacy') refreshPrivacyReport();
    if (tabId === 'engine') refreshAutoStartStatus();
    if (tabId === 'handwriting') redrawHwCanvas();
  }

  function handleHashNavigation() {
    const h = (location.hash || '').replace('#', '').trim();
    if (h && $('tab-' + h)) {
      switchTab(h);
    }
  }

  function applyThemeToDOM(theme) {
    if (!theme) return;
    document.body.className = 'theme-' + (theme.preset || 'pine_gold_glass') + (theme.liquid_glow ? '' : ' no-glow');
    const r = document.documentElement.style;
    const op = Math.max(0.45, Math.min(0.96, theme.glass_opacity || 0.82));
    r.setProperty('--glass-bg', `rgba(9, 32, 24, ${op.toFixed(2)})`);
    r.setProperty('--glass-blur', `${theme.blur_radius || 24}px`);
    r.setProperty('--glass-radius', `${theme.border_radius || 16}px`);
    r.setProperty('--cand-font-size', `${theme.font_size || 20}px`);

    const listEl = $('candList');
    if (listEl) {
      listEl.classList.toggle('vertical', theme.candidate_layout === 'vertical');
      listEl.classList.toggle('horizontal', theme.candidate_layout !== 'vertical');
    }
  }

  function syncAllUI() {
    const cfg = state.cfg;
    if (!cfg) return;
    applyI18nDOM();
    renderOTA();
    renderOTAProgress(state.otaProgress);

    // Stats
    const totalDict = (state.stats.pinyin_entries || 0) + (state.stats.wubi86_entries || 0) + (state.stats.wubi98_entries || 0);
    $('sideDictCount').textContent = totalDict.toLocaleString();
    $('statMainDict').textContent = totalDict.toLocaleString();
    $('statBigrams').textContent = (state.stats.bigram_prefixes || 0).toLocaleString();
    $('statStrokes').textContent = (state.stats.stroke_templates || 0).toLocaleString();

    const onlineActive = !!(cfg.cloud.enabled && cfg.cloud.online_consent && cfg.cloud.provider !== 'local_packs');
    $('sideCloudState').textContent = onlineActive ? t('side_cloud_on') : t('side_cloud_off');

    // Platform indicator (TSF System IME status)
    const hookEl = $('hookIndicator');
    if (state.platform.os === 'windows') {
      if (state.platform.tsf_registered) {
        hookEl.textContent = state.platform.tsf_ipc_active ? t('tsf_active_win') : t('tsf_reg_win');
      } else {
        hookEl.textContent = t('tsf_unreg_win');
      }
    } else {
      hookEl.textContent = `${t('tsf_ready_other')} (${state.platform.os || 'desktop'})`;
    }

    // Status Pill
    $('stLangBtn').textContent = cfg.chinese_mode ? t('lang_cn') : t('lang_en');
    $('stModeSelect').value = cfg.input_mode;
    $('stPuncBtn').textContent = cfg.full_width_punc ? '，。' : ',.';
    $('stPuncBtn').classList.toggle('active', cfg.full_width_punc);
    $('stFuzzyBtn').classList.toggle('active', cfg.fuzzy.enabled);
    $('stCorrBtn').classList.toggle('active', cfg.smart_correction);
    $('stPrivacyIcon').classList.toggle('active', cfg.privacy.privacy_mode);

    const modeNames = {
      pinyin: t('mode_pinyin'),
      shuangpin: `${t('mode_shuangpin')}(${cfg.shuangpin_scheme})`,
      wubi86: t('mode_wubi86'),
      wubi98: t('mode_wubi98'),
      wubipinyin: t('mode_wubipinyin'),
    };
    $('latencyBadge').textContent = `${t('latency_prefix')}: ${state.lastLatencyMs.toFixed(2)} ms`;
    $('cursorModeHint').textContent = t('mode_hint_tpl')
      .replace('{mode}', cfg.chinese_mode ? modeNames[cfg.input_mode] : t('mode_eng_direct'))
      .replace('{punc}', cfg.full_width_punc ? t('punc_cn') : t('punc_en'))
      .replace('{priv}', cfg.privacy.privacy_mode ? t('priv_suffix') : '');

    // Sidebar Privacy Card
    const pCard = $('sidebarPrivacyCard');
    pCard.classList.toggle('privacy-active', cfg.privacy.privacy_mode);
    $('privacyBadgeText').textContent = cfg.privacy.privacy_mode ? t('privacy_active') : t('privacy_guarding');
    $('btnQuickPrivacy').textContent = cfg.privacy.privacy_mode ? t('btn_exit_privacy') : t('btn_enter_privacy');

    // Engine & Fuzzy Tab
    document.querySelectorAll('input[name="inputMode"]').forEach((r) => { r.checked = r.value === cfg.input_mode; });
    $('chkMixedEnglish').checked = cfg.mixed_english;
    $('chkSmartCorrection').checked = cfg.smart_correction;
    $('chkSmartAssociation').checked = cfg.smart_association;
    $('chkEmojiTrigger').checked = cfg.emoji_trigger;
    $('chkFullWidthPunc').checked = cfg.full_width_punc;
    $('shuangpinSelect').value = cfg.shuangpin_scheme;
    renderShuangpinKeymap(cfg.shuangpin_scheme);
    renderAutoStartCard();

    $('chkFuzzyMaster').checked = cfg.fuzzy.enabled;
    document.querySelectorAll('#fuzzyGrid input[data-fuzzy]').forEach((cb) => {
      cb.checked = !!cfg.fuzzy[cb.dataset.fuzzy];
    });

    // Quick Phrases Tab
    renderPhrasesTable();

    // Emoji Tab
    renderEmojiTabs();
    renderEmojiGrid();

    // Cloud & Sync Tab
    renderCloudPacks();
    $('cloudProvider').value = cfg.cloud.provider || 'local_packs';
    $('cloudCustomURL').value = cfg.cloud.custom_url || '';
    $('chkCloudConsent').checked = !!cfg.cloud.online_consent;
    $('chkDictUpdate').checked = !cfg.dict_update || cfg.dict_update.enabled !== false;
    const cloudBanner = $('cloudOnlineStatusBanner');
    cloudBanner.classList.toggle('cloud-on', onlineActive);
    cloudBanner.textContent = onlineActive ? t('cloud_state_on') : t('cloud_state_off');

    $('syncFolderInput').value = cfg.sync.sync_folder || '';
    $('webdavUrl').value = cfg.sync.webdav_url || '';
    $('webdavUser').value = cfg.sync.webdav_user || '';
    $('webdavPass').value = cfg.sync.webdav_pass || '';
    $('lastSyncLabel').textContent = t('last_sync_prefix') + (cfg.sync.last_sync_at || t('last_sync_never'));

    // Voice Tab
    $('chkVoiceAutoPunc').checked = cfg.voice.auto_punctuation;
    $('whisperEndpoint').value = cfg.voice.whisper_endpoint || 'http://127.0.0.1:8178/inference';
    if (!state.voiceListening) {
      $('voiceBtnLabel').textContent = t('voice_start');
      $('voiceStatusText').textContent = t('voice_ready_msg');
    }

    // Theme & Privacy Tab
    document.querySelectorAll('#themePresetGrid .preset-card').forEach((c) => {
      c.classList.toggle('active', c.dataset.preset === cfg.theme.preset);
    });
    const opPct = Math.round((cfg.theme.glass_opacity || 0.82) * 100);
    $('rngOpacity').value = opPct;
    $('valOpacity').textContent = opPct + '%';
    $('rngBlur').value = cfg.theme.blur_radius || 24;
    $('valBlur').textContent = (cfg.theme.blur_radius || 24) + 'px';
    $('rngFont').value = cfg.theme.font_size || 20;
    $('valFont').textContent = (cfg.theme.font_size || 20) + 'px';
    $('rngCount').value = cfg.theme.candidate_count || 7;
    $('valCount').textContent = `${cfg.theme.candidate_count || 7} ${t('count_unit')}`;
    $('selLayout').value = cfg.theme.candidate_layout || 'horizontal';
    $('chkLiquidGlow').checked = cfg.theme.liquid_glow !== false;

    $('chkPauseLearn').checked = cfg.privacy.pause_learning_in_priv;
    $('chkPauseClip').checked = cfg.privacy.pause_clip_in_priv;
    $('chkBlockNet').checked = cfg.privacy.block_network_in_priv;
    $('chkFilterSecret').checked = cfg.privacy.filter_sensitive_clip;
    renderPrivacyReport();
    renderCandidates();
    renderHandwritingInfo();
  }

  async function saveConfig(nextCfg, silent = false) {
    const res = await api('/api/config', 'POST', nextCfg);
    state.cfg = res.config;
    if (res.cloud_packs) state.cloudPacks = res.cloud_packs;
    if (res.cloud_outbound_calls !== undefined) state.cloudOutboundCalls = res.cloud_outbound_calls;
    if (res.autostart) state.autostart = res.autostart;
    if (res.privacy_report) state.privacyReport = res.privacy_report;
    applyThemeToDOM(state.cfg.theme);
    syncAllUI();
    if (!silent) toast(t('toast_saved'));
  }

  // ==================== AUTO-START VERIFICATION ====================
  async function refreshAutoStartStatus() {
    try {
      state.autostart = await api('/api/autostart/status');
      renderAutoStartCard();
    } catch (_) {}
  }

  function renderAutoStartCard() {
    const as = state.autostart || {};
    const stLine = $('asStatusLine');
    if (!stLine) return;
    stLine.classList.toggle('active', !!as.enabled);
    stLine.textContent = as.enabled ? t('as_status_enabled') : t('as_status_clean');

    const rows = [
      [t('as_hkcu'), !!as.registry_hkcu_run],
      [t('as_hklm'), !!as.registry_hklm_run],
      [t('as_startup'), !!as.startup_folder_lnk],
      [t('as_task'), !!as.scheduled_task],
      [t('as_service'), !!as.windows_service],
    ];
    $('asSurfaceGrid').innerHTML = rows.map(([label, present]) => `
      <div class="as-item">
        <span>${escapeHtml(label)}</span>
        <span class="as-badge ${present ? 'present' : 'clean'}">${present ? t('as_present') : t('as_clean')}</span>
      </div>
    `).join('');
    $('asVerifiedAt').textContent = as.last_verified_at ? `${t('as_verified_at')}${as.last_verified_at}` : '';
  }

  // ==================== LIVE SANDBOX IME ====================
  async function querySandbox(raw) {
    state.rawBuf = raw;
    if (!raw) {
      state.displayCode = '';
      state.correctedTo = '';
      state.candidates = [];
      state.page = 0;
      state.selected = 0;
      renderCandidates();
      return;
    }
    try {
      const res = await api('/api/ime/query', 'POST', { raw });
      state.displayCode = res.display_code || raw;
      state.correctedTo = res.corrected_to || '';
      state.candidates = res.candidates || [];
      state.page = 0;
      state.selected = 0;
      state.lastLatencyMs = (res.latency_us || 0) / 1000;
      $('latencyBadge').textContent = `${t('latency_prefix')}: ${state.lastLatencyMs.toFixed(2)} ms`;
      renderCandidates();
    } catch (err) {
      toast(err.message);
    }
  }

  function renderCandidates() {
    const pre = $('candPreedit');
    const corr = $('candCorrected');
    const list = $('candList');
    const pageLbl = $('pageLabel');
    if (!pre || !list) return;

    if (!state.rawBuf) {
      pre.textContent = t('cand_waiting');
      corr.textContent = '';
      pageLbl.textContent = '1/1';
      list.innerHTML = `<div class="cand-placeholder">${escapeHtml(t('cand_placeholder'))}</div>`;
      return;
    }

    pre.textContent = state.displayCode || state.rawBuf;
    corr.textContent = state.correctedTo ? `${t('cand_corrected_prefix')}: ${state.correctedTo}` : '';

    const ps = (state.cfg && state.cfg.theme.candidate_count) || 7;
    const totalPages = Math.max(1, Math.ceil(state.candidates.length / ps));
    if (state.page >= totalPages) state.page = totalPages - 1;
    if (state.page < 0) state.page = 0;
    pageLbl.textContent = `${state.page + 1}/${totalPages}`;

    const start = state.page * ps;
    const slice = state.candidates.slice(start, start + ps);
    if (slice.length === 0) {
      list.innerHTML = `<div class="cand-placeholder">${escapeHtml(t('cand_enter_raw'))} "${escapeHtml(state.rawBuf)}"</div>`;
      return;
    }

    const bmap = t('badge_map') || {};
    list.innerHTML = slice.map((c, idx) => {
      const bText = c.badge ? (bmap[c.badge] || c.badge) : '';
      return `
        <button class="cand-item ${idx === state.selected ? 'active' : ''}" data-idx="${idx}">
          <span class="cand-idx">${idx + 1}.</span>
          <span class="cand-text">${escapeHtml(c.text)}</span>
          ${bText ? `<span class="cand-badge">${escapeHtml(bText)}</span>` : ''}
          ${c.hint && state.cfg.theme.show_pinyin_hint ? `<span class="cand-hint">${escapeHtml(c.hint)}</span>` : ''}
        </button>
      `;
    }).join('');

    list.querySelectorAll('.cand-item').forEach((btn) => {
      btn.addEventListener('click', () => commitCandidateByLocalIndex(Number(btn.dataset.idx)));
    });
  }

  function insertIntoSandbox(text) {
    const ed = $('sandboxEditor');
    const start = ed.selectionStart || ed.value.length;
    const end = ed.selectionEnd || ed.value.length;
    ed.value = ed.value.slice(0, start) + text + ed.value.slice(end);
    const pos = start + text.length;
    ed.setSelectionRange(pos, pos);
    ed.focus();
  }

  async function commitCandidateByLocalIndex(localIdx) {
    const ps = state.cfg.theme.candidate_count || 7;
    const globalIdx = state.page * ps + localIdx;
    const cand = state.candidates[globalIdx];
    if (!cand) {
      if (state.rawBuf) {
        insertIntoSandbox(state.rawBuf);
        await querySandbox('');
      }
      return;
    }

    insertIntoSandbox(cand.text);
    const prev = state.lastCommitted;
    state.lastCommitted = cand.text;

    try {
      const res = await api('/api/ime/commit', 'POST', {
        prev_text: prev,
        word: cand.text,
        code: cand.code || '',
        inject: false,
      });
      if (res.stats) state.stats = res.stats;
      renderAssociations(res.associations || []);
    } catch (_) {}

    if (cand.consume_len && cand.consume_len > 0 && cand.consume_len < state.rawBuf.length) {
      await querySandbox(state.rawBuf.slice(cand.consume_len));
    } else {
      await querySandbox('');
    }
  }

  function renderAssociations(items) {
    const box = $('assocItems');
    if (!items || items.length === 0) {
      box.innerHTML = `<span class="muted small">${escapeHtml(t('assoc_none'))}</span>`;
      return;
    }
    box.innerHTML = items.map((it) => `<button class="assoc-chip" data-word="${escapeHtml(it.text)}">${escapeHtml(it.text)}</button>`).join('');
    box.querySelectorAll('.assoc-chip').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const w = btn.dataset.word;
        insertIntoSandbox(w);
        const prev = state.lastCommitted;
        state.lastCommitted = w;
        const res = await api('/api/ime/commit', 'POST', { prev_text: prev, word: w, code: '', inject: false });
        renderAssociations(res.associations || []);
      });
    });
  }

  async function handleSandboxKeyDown(e) {
    if (e.key === 'Shift') {
      state.shiftOnly = true;
      return;
    }
    state.shiftOnly = false;

    if (e.ctrlKey || e.altKey || e.metaKey) return;
    if (!state.cfg || !state.cfg.chinese_mode) return;

    const composing = state.rawBuf.length > 0;

    if (e.key.length === 1 && /^[a-zA-Z]$/.test(e.key)) {
      e.preventDefault();
      await querySandbox(state.rawBuf + e.key);
      return;
    }

    if (composing && (e.key === "'" || (e.key === ';' && state.cfg.input_mode === 'shuangpin'))) {
      e.preventDefault();
      await querySandbox(state.rawBuf + e.key);
      return;
    }

    if (composing) {
      if (e.key === 'Backspace') { e.preventDefault(); await querySandbox(state.rawBuf.slice(0, -1)); return; }
      if (e.key === 'Escape') { e.preventDefault(); await querySandbox(''); return; }
      if (e.key === 'Enter') { e.preventDefault(); insertIntoSandbox(state.rawBuf); await querySandbox(''); return; }
      if (e.key === ' ') { e.preventDefault(); await commitCandidateByLocalIndex(state.selected); return; }
      if (/^[1-9]$/.test(e.key)) {
        const idx = Number(e.key) - 1;
        if (idx < (state.cfg.theme.candidate_count || 7)) {
          e.preventDefault();
          await commitCandidateByLocalIndex(idx);
          return;
        }
      }
      if (e.key === '-' || e.key === ',' || e.key === 'PageUp') {
        e.preventDefault(); state.page = Math.max(0, state.page - 1); state.selected = 0; renderCandidates(); return;
      }
      if (e.key === '=' || e.key === '.' || e.key === 'PageDown') {
        e.preventDefault();
        const ps = state.cfg.theme.candidate_count || 7;
        state.page = Math.min(Math.max(0, Math.ceil(state.candidates.length / ps) - 1), state.page + 1);
        state.selected = 0; renderCandidates(); return;
      }
      if (e.key === 'ArrowRight' || e.key === 'ArrowDown') {
        e.preventDefault();
        const ps = state.cfg.theme.candidate_count || 7;
        const curLen = Math.min(ps, state.candidates.length - state.page * ps);
        if (curLen > 0) state.selected = (state.selected + 1) % curLen;
        renderCandidates(); return;
      }
      if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') {
        e.preventDefault();
        const ps = state.cfg.theme.candidate_count || 7;
        const curLen = Math.min(ps, state.candidates.length - state.page * ps);
        if (curLen > 0) state.selected = (state.selected - 1 + curLen) % curLen;
        renderCandidates(); return;
      }
    }

    const puncChars = ',.?!:;()[]<>\\^_~$"\'';
    if (!composing && state.cfg.full_width_punc && e.key.length === 1 && puncChars.includes(e.key)) {
      e.preventDefault();
      const ed = $('sandboxEditor');
      const pos = ed.selectionStart || ed.value.length;
      const prevChar = pos > 0 ? ed.value[pos - 1] : '';
      try {
        const res = await api('/api/ime/punctuation', 'POST', { char: e.key, prev_char: prevChar });
        insertIntoSandbox(res.output || e.key);
      } catch (_) {
        insertIntoSandbox(e.key);
      }
    }
  }

  async function handleSandboxKeyUp(e) {
    if (e.key === 'Shift' && state.shiftOnly) {
      state.shiftOnly = false;
      if (state.rawBuf) {
        insertIntoSandbox(state.rawBuf);
        await querySandbox('');
      }
      state.cfg.chinese_mode = !state.cfg.chinese_mode;
      await saveConfig(state.cfg, true);
      toast(state.cfg.chinese_mode ? t('toast_lang_cn') : t('toast_lang_en'));
    }
  }

  // ==================== HANDWRITING PAD ====================
  function initHandwritingCanvas() {
    const canvas = $('hwCanvas');
    const getPos = (ev) => {
      const rect = canvas.getBoundingClientRect();
      const clientX = ev.touches ? ev.touches[0].clientX : ev.clientX;
      const clientY = ev.touches ? ev.touches[0].clientY : ev.clientY;
      return {
        x: ((clientX - rect.left) / rect.width) * canvas.width,
        y: ((clientY - rect.top) / rect.height) * canvas.height,
      };
    };

    const startStroke = (ev) => {
      ev.preventDefault();
      state.hwDrawing = true;
      state.hwCurrent = [getPos(ev)];
      redrawHwCanvas();
    };
    const moveStroke = (ev) => {
      if (!state.hwDrawing) return;
      ev.preventDefault();
      const p = getPos(ev);
      const last = state.hwCurrent[state.hwCurrent.length - 1];
      if (!last || Math.hypot(p.x - last.x, p.y - last.y) >= 3) {
        state.hwCurrent.push(p);
        redrawHwCanvas();
      }
    };
    const endStroke = async () => {
      if (!state.hwDrawing) return;
      state.hwDrawing = false;
      if (state.hwCurrent.length > 0) {
        state.hwStrokes.push(state.hwCurrent);
        state.hwCurrent = [];
        redrawHwCanvas();
        await recognizeHandwriting();
      }
    };

    canvas.addEventListener('mousedown', startStroke);
    canvas.addEventListener('mousemove', moveStroke);
    window.addEventListener('mouseup', endStroke);
    canvas.addEventListener('touchstart', startStroke, { passive: false });
    canvas.addEventListener('touchmove', moveStroke, { passive: false });
    canvas.addEventListener('touchend', endStroke);
    redrawHwCanvas();
  }

  function redrawHwCanvas() {
    const canvas = $('hwCanvas');
    if (!canvas) return;
    const ctx = canvas.getContext('2d');
    const w = canvas.width, h = canvas.height;
    ctx.clearRect(0, 0, w, h);

    ctx.save();
    ctx.strokeStyle = 'rgba(212, 175, 55, 0.22)';
    ctx.lineWidth = 1;
    ctx.setLineDash([6, 6]);
    ctx.beginPath();
    ctx.moveTo(w / 2, 14); ctx.lineTo(w / 2, h - 14);
    ctx.moveTo(14, h / 2); ctx.lineTo(w - 14, h / 2);
    ctx.stroke();
    ctx.strokeStyle = 'rgba(212, 175, 55, 0.10)';
    ctx.beginPath();
    ctx.moveTo(14, 14); ctx.lineTo(w - 14, h - 14);
    ctx.moveTo(w - 14, 14); ctx.lineTo(14, h - 14);
    ctx.stroke();
    ctx.restore();

    const drawPath = (pts) => {
      if (!pts || pts.length === 0) return;
      ctx.save();
      ctx.lineCap = 'round';
      ctx.lineJoin = 'round';
      ctx.strokeStyle = '#f4dc8d';
      ctx.shadowColor = 'rgba(212, 175, 55, 0.55)';
      ctx.shadowBlur = 10;
      ctx.lineWidth = 6.5;
      ctx.beginPath();
      ctx.moveTo(pts[0].x, pts[0].y);
      for (let i = 1; i < pts.length; i++) ctx.lineTo(pts[i].x, pts[i].y);
      if (pts.length === 1) ctx.lineTo(pts[0].x + 0.5, pts[0].y + 0.5);
      ctx.stroke();
      ctx.restore();
    };

    state.hwStrokes.forEach(drawPath);
    if (state.hwCurrent.length > 0) drawPath(state.hwCurrent);
  }

  function renderHandwritingInfo() {
    const res = state.hwLastRes;
    if (!res || state.hwStrokes.length === 0) {
      $('hwStrokeSeq').textContent = t('hw_none');
      $('hwStrokeCount').textContent = `0 ${t('hw_strokes_unit')}`;
      $('hwCandidates').innerHTML = `<div class="empty-hint">${escapeHtml(t('hw_empty_hint'))}</div>`;
      return;
    }
    const labels = { h: t('stroke_h'), s: t('stroke_s'), p: t('stroke_p'), n: t('stroke_n'), z: t('stroke_z') };
    const pretty = (res.detected_strokes || '').split('').map((c) => labels[c] || c).join(' · ');
    $('hwStrokeSeq').textContent = pretty || t('hw_none');
    $('hwStrokeCount').textContent = `${res.stroke_count || 0} ${t('hw_strokes_unit')}`;

    const box = $('hwCandidates');
    const cands = res.candidates || [];
    if (cands.length === 0) {
      box.innerHTML = `<div class="empty-hint">${escapeHtml(t('hw_nomatch_hint'))}</div>`;
      return;
    }
    box.innerHTML = cands.map((c) => `
      <button class="hw-char-btn" data-char="${escapeHtml(c.char)}">
        <span class="hw-char-glyph">${escapeHtml(c.char)}</span>
        <span class="hw-char-conf">${Math.round(c.confidence * 100)}%</span>
      </button>
    `).join('');

    box.querySelectorAll('.hw-char-btn').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const ch = btn.dataset.char;
        $('hwOutputText').value += ch;
        insertIntoSandbox(ch);
        if ($('hwDirectInject').checked) {
          await api('/api/ime/inject', 'POST', { text: ch });
        }
        state.hwStrokes = [];
        state.hwLastRes = null;
        redrawHwCanvas();
        renderHandwritingInfo();
        toast(ch);
      });
    });
  }

  async function recognizeHandwriting() {
    if (state.hwStrokes.length === 0) {
      state.hwLastRes = null;
      renderHandwritingInfo();
      return;
    }
    try {
      state.hwLastRes = await api('/api/handwriting/recognize', 'POST', { strokes: state.hwStrokes, limit: 12 });
      renderHandwritingInfo();
    } catch (err) {
      toast(err.message);
    }
  }

  // ==================== VOICE INPUT ====================
  function toggleVoiceRecognition() {
    const SpeechRec = window.SpeechRecognition || window.webkitSpeechRecognition;
    if (state.voiceListening && state.recognition) {
      state.recognition.stop();
      return;
    }
    if (!SpeechRec) {
      $('voiceStatusText').textContent = t('voice_unsupported');
      toast(t('voice_unsupported'));
      return;
    }

    const rec = new SpeechRec();
    rec.lang = (state.cfg && state.cfg.voice.language) || 'zh-CN';
    rec.continuous = true;
    rec.interimResults = true;

    rec.onstart = () => {
      state.voiceListening = true;
      $('btnVoiceToggle').classList.add('listening');
      $('voiceWave').classList.add('active');
      $('voiceBtnLabel').textContent = t('voice_listening');
      $('voiceStatusText').textContent = t('voice_listening_msg');
    };
    rec.onresult = (event) => {
      let finalStr = '', interimStr = '';
      for (let i = 0; i < event.results.length; i++) {
        if (event.results[i].isFinal) finalStr += event.results[i][0].transcript;
        else interimStr += event.results[i][0].transcript;
      }
      $('voiceTranscript').value = finalStr + interimStr;
    };
    rec.onerror = (ev) => {
      $('voiceStatusText').textContent = `Voice status: ${ev.error}`;
    };
    rec.onend = () => {
      state.voiceListening = false;
      $('btnVoiceToggle').classList.remove('listening');
      $('voiceWave').classList.remove('active');
      $('voiceBtnLabel').textContent = t('voice_start');
    };

    state.recognition = rec;
    rec.start();
  }

  // ==================== EMOJI & KAOMOJI ====================
  function renderEmojiTabs() {
    const host = $('emojiTabs');
    host.innerHTML = state.emojiCategories.map((c) => {
      const catLabel = t('emoji_cat_' + c.id) !== ('emoji_cat_' + c.id) ? t('emoji_cat_' + c.id) : c.name;
      return `
        <button class="emoji-tab ${c.id === state.activeEmojiCat ? 'active' : ''}" data-cat="${c.id}">
          ${c.icon} ${escapeHtml(catLabel)}
        </button>
      `;
    }).join('');
    host.querySelectorAll('.emoji-tab').forEach((btn) => {
      btn.addEventListener('click', () => {
        state.activeEmojiCat = btn.dataset.cat;
        $('emojiSearch').value = '';
        renderEmojiTabs();
        renderEmojiGrid();
      });
    });
  }

  function renderEmojiGrid(customItems = null) {
    const grid = $('emojiGrid');
    let items = customItems;
    let isKaomoji = false;
    if (!items) {
      const cat = state.emojiCategories.find((c) => c.id === state.activeEmojiCat) || state.emojiCategories[0];
      items = cat ? cat.items : [];
      isKaomoji = cat && cat.id === 'kaomoji';
    }
    grid.classList.toggle('kaomoji-mode', isKaomoji);
    if (!items || items.length === 0) {
      grid.innerHTML = `<div class="empty-hint">${escapeHtml(t('emoji_empty'))}</div>`;
      return;
    }
    grid.innerHTML = items.map((em) => `<button class="emoji-btn" data-em="${escapeHtml(em)}">${escapeHtml(em)}</button>`).join('');
    grid.querySelectorAll('.emoji-btn').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const em = btn.dataset.em;
        insertIntoSandbox(em);
        const res = await api('/api/emoji/use', 'POST', { emoji: em, inject: true });
        if (res.categories) state.emojiCategories = res.categories;
        toast(em);
      });
    });
  }

  // ==================== CLIPBOARD ====================
  async function refreshClipboard(query = '') {
    try {
      const res = await api('/api/clipboard?q=' + encodeURIComponent(query));
      $('clipPausedBanner').classList.toggle('hidden', !res.paused);
      const list = $('clipList');
      const items = res.items || [];
      if (items.length === 0) {
        list.innerHTML = `<div class="empty-hint">${escapeHtml(t('clip_empty'))}</div>`;
        return;
      }
      list.innerHTML = items.map((it) => `
        <div class="clip-item ${it.pinned ? 'pinned' : ''}">
          <div class="clip-body">
            <div class="clip-text">${escapeHtml(it.preview)}</div>
            <div class="clip-meta">${it.pinned ? t('clip_pinned_tag') : ''}${escapeHtml(it.source)} · ${it.char_count} ${t('clip_chars_unit')} · ${it.created_at}</div>
          </div>
          <div class="clip-actions">
            <button class="btn-mini-gold" data-clip-paste="${it.id}">${t('btn_clip_paste')}</button>
            <button class="btn-mini-gold" data-clip-pin="${it.id}">${it.pinned ? t('btn_clip_unpin') : t('btn_clip_pin')}</button>
            <button class="btn-mini-gold" data-clip-del="${it.id}">${t('btn_delete')}</button>
          </div>
        </div>
      `).join('');

      const byId = Object.fromEntries(items.map((x) => [x.id, x]));
      list.querySelectorAll('[data-clip-paste]').forEach((b) => b.addEventListener('click', async () => {
        const it = byId[b.dataset.clipPaste];
        if (!it) return;
        insertIntoSandbox(it.text);
        await api('/api/clipboard/paste', 'POST', { text: it.text, inject: true });
        toast(t('toast_pushed_tsf'));
      }));
      list.querySelectorAll('[data-clip-pin]').forEach((b) => b.addEventListener('click', async () => {
        await api('/api/clipboard/pin', 'POST', { id: b.dataset.clipPin });
        refreshClipboard($('clipSearch').value);
      }));
      list.querySelectorAll('[data-clip-del]').forEach((b) => b.addEventListener('click', async () => {
        await api('/api/clipboard/delete', 'POST', { id: b.dataset.clipDel });
        refreshClipboard($('clipSearch').value);
      }));
    } catch (_) {}
  }

  // ==================== QUICK PHRASES ====================
  function renderPhrasesTable() {
    const tbody = $('phraseTableBody');
    const list = (state.cfg && state.cfg.quick_phrases) || [];
    tbody.innerHTML = list.map((qp, idx) => `
      <tr>
        <td><span class="trigger-code">${escapeHtml(qp.trigger)}</span></td>
        <td>${escapeHtml(qp.category || t('qp_cat_default'))}</td>
        <td>${escapeHtml(qp.content)}</td>
        <td><input type="checkbox" data-qp-toggle="${idx}" ${qp.enabled ? 'checked' : ''} /></td>
        <td><button class="btn-mini-gold" data-qp-del="${idx}">${t('btn_delete')}</button></td>
      </tr>
    `).join('');

    tbody.querySelectorAll('[data-qp-toggle]').forEach((cb) => cb.addEventListener('change', async () => {
      state.cfg.quick_phrases[Number(cb.dataset.qpToggle)].enabled = cb.checked;
      await saveConfig(state.cfg, true);
      toast(t('toast_saved'));
    }));
    tbody.querySelectorAll('[data-qp-del]').forEach((btn) => btn.addEventListener('click', async () => {
      state.cfg.quick_phrases.splice(Number(btn.dataset.qpDel), 1);
      await saveConfig(state.cfg);
    }));
  }

  // ==================== SHUANGPIN KEYMAP & OFFLINE PACKS ====================
  function renderShuangpinKeymap(schemeId) {
    const host = $('spKeymap');
    const tbl = state.shuangpinSchemes[schemeId];
    if (!tbl) { host.innerHTML = ''; return; }
    const keys = 'qwertyuiopasdfghjklzxcvbnm;'.split('');
    host.innerHTML = keys.map((k) => {
      const code = k.charCodeAt(0);
      const fin = (tbl.finals && tbl.finals[code]) ? tbl.finals[code].join('/') : '';
      const ini = (tbl.initials && tbl.initials[code]) ? tbl.initials[code] : '';
      return `
        <div class="sp-key">
          <div class="sp-key-ch">${k.toUpperCase()}</div>
          ${ini ? `<div class="sp-key-init">${ini}</div>` : ''}
          <div class="sp-key-fin">${fin || '·'}</div>
        </div>
      `;
    }).join('');
  }

  function renderCloudPacks() {
    const host = $('cloudPackList');
    host.innerHTML = state.cloudPacks.map((p) => {
      const nameKey = 'pack_' + p.id + '_n';
      const descKey = 'pack_' + p.id + '_d';
      const pName = t(nameKey) !== nameKey ? t(nameKey) : p.name;
      const pDesc = t(descKey) !== descKey ? t(descKey) : p.description;
      return `
        <label class="pack-item">
          <div class="pack-meta">
            <strong>${escapeHtml(pName)} (${p.count} ${t('pack_words_unit')})</strong>
            <small>${escapeHtml(pDesc)}</small>
          </div>
          <input type="checkbox" data-pack="${p.id}" ${p.active ? 'checked' : ''} />
        </label>
      `;
    }).join('');
  }

  // ==================== PRIVACY AUDITOR ====================
  async function refreshPrivacyReport() {
    try {
      state.privacyReport = await api('/api/privacy/report');
      renderPrivacyReport();
    } catch (_) {}
  }

  function renderPrivacyReport() {
    const rep = state.privacyReport || {};
    $('kpiTelemetry').textContent = String(rep.telemetry_packets_sent || 0);
    $('kpiCloudCalls').textContent = String(state.cloudOutboundCalls || 0);
    $('kpiBlocked').textContent = String(rep.blocked_requests || 0);
    $('kpiLearning').textContent = rep.learning_paused ? t('learn_paused') : t('learn_normal');

    const logBox = $('auditLogList');
    const logs = rep.audit_log || [];
    logBox.innerHTML = logs.map((e) => {
      const isBlk = e.status !== 'ALLOWED';
      const reasonTxt = (state.lang === 'en') ? localizeAuditReason(e.status, e.component) : e.reason;
      return `
        <div class="audit-row">
          <div>
            <strong>${escapeHtml(e.timestamp)}</strong> · [${escapeHtml(e.component)}] ${escapeHtml(reasonTxt)}
          </div>
          <span class="audit-badge ${isBlk ? 'blocked' : 'allowed'}">${escapeHtml(e.status)}</span>
        </div>
      `;
    }).join('');
  }

  function localizeAuditReason(status, component) {
    if (status === 'BLOCKED_TELEMETRY') return 'Zero-Telemetry architecture active: zero analytics/tracking modules';
    if (status === 'BLOCKED_PRIVACY') return `Blocked outbound ${component} call while Privacy Mode is ON`;
    if (status === 'CLOUD_DISABLED') return 'Online Cloud disabled: connections closed immediately, zero retries';
    return `User-consented ${component} request allowed`;
  }

  // ==================== EVENT BINDING ====================

  // ==================== OTA SOFTWARE UPDATE ====================
  // Check runs only on explicit user click (zero background network).
  // The new version + release notes are shown first; downloading and
  // replacing happen only after the user confirms in the dialog.
  function renderOTA() {
    const verEl = $('otaCurrentVersion');
    if (verEl) verEl.textContent = state.version ? 'v' + state.version : '--';
    // A config/language refresh mid-update must not overwrite the
    // in-flight status or resurrect the apply button; the progress
    // card itself is re-rendered from state.otaProgress separately.
    if (state.otaBusy) return;
    const statusEl = $('otaStatusMsg');
    const notesEl = $('otaNotes');
    const warnEl = $('otaApplyWarn');
    const applyBtn = $('btnApplyUpdate');
    if (!statusEl || !notesEl || !applyBtn) return;
    const res = state.ota;
    notesEl.hidden = true;
    if (warnEl) warnEl.hidden = true;
    applyBtn.hidden = true;
    if (!res) { statusEl.textContent = ''; return; }
    if (res.status === 'latest') {
      statusEl.textContent = t('ota_latest');
    } else if (res.status === 'no_release') {
      statusEl.textContent = t('ota_no_release');
    } else if (res.status === 'error') {
      statusEl.textContent = t('ota_error').replace('{msg}', res.error || '');
    } else if (res.status === 'update' && res.updatable) {
      statusEl.textContent = t('ota_update_found').replace('{v}', res.latest_version || '');
      notesEl.textContent = res.notes || '';
      notesEl.hidden = !res.notes;
      if (warnEl) warnEl.hidden = false;
      applyBtn.hidden = false;
    } else if (res.status === 'update') {
      // Newer release exists but was refused (e.g. no .sha256 asset).
      statusEl.textContent = t('ota_not_updatable').replace('{v}', res.latest_version || '');
      notesEl.textContent = res.notes || '';
      notesEl.hidden = !res.notes;
    }
  }


  const OTA_STAGE_ORDER = ['checking', 'downloading', 'verifying', 'backing_up', 'installing', 'done'];

  function fmtBytes(n) {
    if (!n && n !== 0) return '--';
    if (n < 1024) return n + ' B';
    if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
    return (n / 1024 / 1024).toFixed(2) + ' MB';
  }
  function fmtETA(sec) {
    if (sec === null || sec === undefined || sec < 0) return t('ota_eta_unknown');
    sec = Math.ceil(sec);
    if (sec < 60) return sec + 's';
    return Math.floor(sec / 60) + 'm ' + (sec % 60) + 's';
  }

  const OTA_ACTIVE_STAGES = ['checking', 'downloading', 'verifying', 'backing_up', 'installing'];
  function otaIsActive(prog) { return !!prog && OTA_ACTIVE_STAGES.includes(prog.stage); }
  function otaIsTerminal(prog) { return !!prog && ['done', 'failed', 'cancelled'].includes(prog.stage); }

  // Synchronous optimistic card: rendered in the click handler itself,
  // before any fetch, so confirming an update always shows progress
  // immediately — even if the first poll races the server starting the
  // run and returns a stale idle/terminal snapshot from a previous run.
  function showOTAProgressOptimistic(version) {
    state.otaBusy = true;
    state.otaSawActive = false;
    state.otaCancelling = false;
    state.otaLastSeq = 0;
    state.otaLastStage = 'checking';
    renderOTAProgress({
      stage: 'checking', version: version || '', downloaded: 0, total: 0,
      percent: 0, speed_bps: 0, eta_seconds: -1, cancellable: false,
    }, true);
    const box = $('otaProgress');
    if (box && box.scrollIntoView) box.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
  }

  function renderOTAProgress(prog, force) {
    const box = $('otaProgress');
    if (!box) return;
    if (!prog || prog.stage === 'idle') {
      // A stale pre-start snapshot must never swallow the card while a
      // check/apply is in flight locally.
      if (state.otaBusy && !force) return;
      state.otaProgress = prog || null;
      state.otaRenderKey = '';
      box.hidden = true;
      return;
    }
    // Stale terminal snapshot from a previous run, seen before this
    // run's first active snapshot: ignore it, keep the optimistic card.
    if (!force && state.otaBusy && otaIsTerminal(prog) && !state.otaSawActive) return;
    // Out-of-order poll response: never go backwards.
    if (!force && prog.seq && state.otaLastSeq && prog.seq < state.otaLastSeq) return;
    if (prog.seq) state.otaLastSeq = Math.max(state.otaLastSeq || 0, prog.seq);
    if (!prog.version && state.otaProgress && state.otaProgress.version) {
      prog = Object.assign({}, prog, { version: state.otaProgress.version });
    }
    if (otaIsActive(prog)) state.otaSawActive = true;
    if (prog.cancelling) state.otaCancelling = true;
    if (otaIsTerminal(prog)) state.otaCancelling = false;
    state.otaProgress = prog;
    box.hidden = false;
    // Throttle DOM writes: skip re-rendering an unchanged snapshot
    // (language is in the key so a zh/en toggle still re-labels).
    const renderKey = [state.lang, prog.stage, prog.version || '',
      Math.round((prog.percent || 0) * 10), prog.downloaded || 0, prog.total || 0,
      Math.round((prog.speed_bps || 0) / 1024), Math.round(prog.eta_seconds == null ? -1 : prog.eta_seconds),
      prog.cancellable ? 1 : 0, state.otaCancelling ? 1 : 0, prog.error || ''].join('|');
    if (!force && renderKey === state.otaRenderKey) return;
    state.otaRenderKey = renderKey;
    const stage = prog.stage;
    if (OTA_STAGE_ORDER.includes(stage)) state.otaLastStage = stage;
    const activeStage = OTA_STAGE_ORDER.includes(stage) ? stage : (state.otaLastStage || 'checking');
    const activeIdx = OTA_STAGE_ORDER.indexOf(activeStage);
    document.querySelectorAll('#otaSteps li').forEach((li) => {
      const idx = OTA_STAGE_ORDER.indexOf(li.dataset.stage);
      li.classList.toggle('active', idx === activeIdx && stage !== 'done');
      li.classList.toggle('complete', idx < activeIdx || stage === 'done');
    });
    let label = t('ota_stage_' + stage) || stage;
    if (stage === 'failed') label = label.replace('{msg}', prog.error || '');
    if (stage === 'done' && prog.version) label = t('ota_done_version').replace('{v}', prog.version);
    if (state.otaCancelling && otaIsActive(prog)) label = t('ota_cancelling');
    $('otaStageLabel').textContent = label;
    const pct = Math.max(0, Math.min(100, prog.percent || 0));
    // Stages without a meaningful percent get a moving indeterminate
    // bar instead of a frozen 0%/100% that looks like nothing happens
    // (checking can take a while when mirrors are tried in turn).
    const indeterminate = stage === 'checking'
      || (stage === 'downloading' && !prog.total)
      || ((stage === 'backing_up' || stage === 'installing') && (pct <= 0 || pct >= 100));
    $('otaPercent').textContent = indeterminate ? '…' : Math.round(pct) + '%';
    const bar = $('otaBar');
    bar.classList.toggle('indeterminate', indeterminate);
    bar.setAttribute('aria-valuenow', String(Math.round(pct)));
    $('otaBarFill').style.width = pct + '%';
    const showMeta = stage === 'downloading' || stage === 'verifying';
    $('otaSizeMeta').textContent = showMeta
      ? t('ota_size_meta').replace('{done}', fmtBytes(prog.downloaded || 0)).replace('{total}', prog.total ? fmtBytes(prog.total) : '--')
      : '';
    $('otaSpeedMeta').textContent = stage === 'downloading'
      ? t('ota_speed_meta').replace('{speed}', fmtBytes(Math.round(prog.speed_bps || 0)) + '/s')
      : '';
    $('otaEtaMeta').textContent = stage === 'downloading'
      ? t('ota_eta_meta').replace('{eta}', fmtETA(prog.eta_seconds))
      : '';
    const cancelBtn = $('btnCancelUpdate');
    if (cancelBtn) {
      cancelBtn.hidden = !(prog.cancellable || state.otaCancelling);
      cancelBtn.disabled = state.otaCancelling;
      cancelBtn.textContent = t(state.otaCancelling ? 'ota_cancelling' : 'ota_cancel');
    }
  }

  async function pollOTAProgressOnce(gen) {
    if (state.otaPollInFlight) return state.otaProgress;
    state.otaPollInFlight = true;
    try {
      const prog = await api('/api/ota/progress', 'GET');
      if (gen === undefined || gen === state.otaPollGen) {
        renderOTAProgress(prog);
        if (otaIsTerminal(prog) && state.otaSawActive && !state.otaBusy) {
          // Resumed (page reopened) run finished: stop and free the UI.
          stopOTAProgressPolling();
          const checkBtn = $('btnCheckUpdate');
          const applyBtn = $('btnApplyUpdate');
          if (checkBtn) checkBtn.disabled = false;
          if (applyBtn) applyBtn.disabled = false;
          const statusEl = $('otaStatusMsg');
          if (statusEl && prog.stage === 'cancelled') statusEl.textContent = t('ota_stage_cancelled');
          if (statusEl && prog.stage === 'failed') statusEl.textContent = t('ota_failed').replace('{msg}', prog.error || '');
        }
      }
      return prog;
    } catch (e) { return null; } finally { state.otaPollInFlight = false; }
  }
  // Final authoritative poll after the apply/check request settled:
  // wait out any in-flight poll first so its (now stale) response
  // cannot be the last thing rendered.
  async function pollOTAProgressFinal() {
    while (state.otaPollInFlight) await new Promise((r) => setTimeout(r, 50));
    return pollOTAProgressOnce();
  }
  function startOTAProgressPolling() {
    stopOTAProgressPolling();
    const gen = state.otaPollGen;
    const tick = async () => {
      await pollOTAProgressOnce(gen);
      if (gen !== state.otaPollGen) return;
      // setTimeout chain, not setInterval: the next poll is scheduled
      // only after the previous finished, so slow polls never overlap
      // or pile up and a stale snapshot cannot land after a newer one.
      state.otaPollTimer = setTimeout(tick, 500);
    };
    tick();
  }
  function stopOTAProgressPolling() {
    state.otaPollGen = (state.otaPollGen || 0) + 1;
    if (state.otaPollTimer) { clearTimeout(state.otaPollTimer); state.otaPollTimer = null; }
  }
  // Page (re)opened while an update is already running (started in
  // another tab, or before a refresh): show the card and resume
  // polling instead of leaving the update invisible.
  async function resumeOTAProgressIfActive() {
    try {
      const prog = await api('/api/ota/progress', 'GET');
      if (!otaIsActive(prog)) return;
      state.otaSawActive = true;
      renderOTAProgress(prog, true);
      const checkBtn = $('btnCheckUpdate');
      const applyBtn = $('btnApplyUpdate');
      if (checkBtn) checkBtn.disabled = true;
      if (applyBtn) applyBtn.disabled = true;
      startOTAProgressPolling();
    } catch (e) { /* server not ready yet; card stays hidden */ }
  }
  async function cancelUpdate() {
    if (state.otaCancelling) return;
    const btn = $('btnCancelUpdate');
    const statusEl = $('otaStatusMsg');
    // Explicit immediate feedback; the stage transition itself is
    // asynchronous on the server.
    state.otaCancelling = true;
    if (btn) { btn.disabled = true; btn.textContent = t('ota_cancelling'); }
    if (statusEl) statusEl.textContent = t('ota_cancelling');
    if (state.otaProgress) renderOTAProgress(state.otaProgress, true);
    try {
      const out = await api('/api/ota/cancel', 'POST', {});
      if (out && out.progress) renderOTAProgress(out.progress, true);
    } catch (err) {
      // Refused (409): already backing up/installing, or nothing is
      // running. Say so plainly and show the authoritative snapshot.
      state.otaCancelling = false;
      if (err.data && err.data.progress) renderOTAProgress(err.data.progress, true);
      if (statusEl) statusEl.textContent = t('ota_cancel_refused');
      if (btn) btn.disabled = false;
      return;
    }
    await pollOTAProgressOnce();
  }

  async function checkForUpdate() {
    const btn = $('btnCheckUpdate');
    if (btn) btn.disabled = true;
    const statusEl = $('otaStatusMsg');
    if (statusEl) statusEl.textContent = t('ota_checking');
    showOTAProgressOptimistic('');
    startOTAProgressPolling();
    try {
      state.ota = await api('/api/ota/check', 'POST', {});
    } catch (err) {
      state.ota = { status: 'error', error: err.message };
    } finally {
      stopOTAProgressPolling();
      state.otaBusy = false;
      const prog = await pollOTAProgressFinal();
      if (!prog || prog.stage === 'idle') renderOTAProgress(prog, true); // hide; a failed card stays visible
      if (btn) btn.disabled = false;
      renderOTA();
    }
  }

  async function applyUpdate() {
    const res = state.ota;
    if (!res || res.status !== 'update' || !res.updatable) return;
    const ok = window.confirm(t('ota_confirm').replace('{v}', res.latest_version || ''));
    if (!ok) return; // declining the dialog changes nothing on screen
    const btn = $('btnApplyUpdate');
    const checkBtn = $('btnCheckUpdate');
    if (btn) btn.disabled = true;
    if (checkBtn) checkBtn.disabled = true;
    const statusEl = $('otaStatusMsg');
    if (statusEl) statusEl.textContent = t('ota_applying');
    // Progress card first, synchronously, before the apply fetch.
    showOTAProgressOptimistic(res.latest_version || '');
    startOTAProgressPolling();
    try {
      const out = await api('/api/ota/apply', 'POST', { confirmed: true });
      stopOTAProgressPolling();
      state.otaBusy = false;
      if (out.progress) renderOTAProgress(out.progress, true);
      else await pollOTAProgressFinal();
      if (statusEl) statusEl.textContent = t('ota_apply_started');
      toast(out.message || t('ota_apply_started'));
    } catch (err) {
      stopOTAProgressPolling();
      state.otaBusy = false;
      const prog = (err.data && err.data.progress) ? err.data.progress : await pollOTAProgressFinal();
      if (prog && prog.stage !== 'idle') {
        renderOTAProgress(prog, true);
      } else {
        // No server snapshot (e.g. request never reached the run):
        // still show an explicit failure card, never a vanished one.
        renderOTAProgress({
          stage: 'failed', version: res.latest_version || '', percent: 100,
          downloaded: 0, total: 0, speed_bps: 0, eta_seconds: -1,
          cancellable: false, error: err.message,
        }, true);
      }
      if (prog && prog.stage === 'cancelled') {
        if (statusEl) statusEl.textContent = t('ota_stage_cancelled');
      } else if (statusEl) {
        statusEl.textContent = t('ota_failed').replace('{msg}', err.message);
      }
      if (btn) btn.disabled = false;
      if (checkBtn) checkBtn.disabled = false;
    }
  }

  function bindEvents() {
    document.querySelectorAll('.nav-item').forEach((btn) => {
      btn.addEventListener('click', () => switchTab(btn.dataset.tab));
    });
    document.querySelectorAll('[data-jump]').forEach((btn) => {
      btn.addEventListener('click', () => switchTab(btn.dataset.jump));
    });
    window.addEventListener('hashchange', handleHashNavigation);

    // Instant zh-CN <-> English UI language toggle (clear transient previous-language toasts)
    $('btnUiLang').addEventListener('click', async () => {
      $('toastHost').innerHTML = '';
      if ($('syncStatusMsg')) $('syncStatusMsg').textContent = '';
      state.lang = state.lang === 'zh-CN' ? 'en' : 'zh-CN';
      state.cfg.language = state.lang;
      await saveConfig(state.cfg, true);
      refreshClipboard($('clipSearch').value);
    });

    // Status pill controls
    $('stLangBtn').addEventListener('click', async () => {
      state.cfg.chinese_mode = !state.cfg.chinese_mode;
      await saveConfig(state.cfg, true);
      toast(state.cfg.chinese_mode ? t('toast_lang_cn') : t('toast_lang_en'));
    });
    $('stModeSelect').addEventListener('change', async (e) => {
      state.cfg.input_mode = e.target.value;
      await saveConfig(state.cfg, true);
      if (state.rawBuf) await querySandbox(state.rawBuf);
    });
    $('stPuncBtn').addEventListener('click', async () => {
      state.cfg.full_width_punc = !state.cfg.full_width_punc;
      await saveConfig(state.cfg, true);
    });
    $('stFuzzyBtn').addEventListener('click', async () => {
      state.cfg.fuzzy.enabled = !state.cfg.fuzzy.enabled;
      await saveConfig(state.cfg, true);
      if (state.rawBuf) await querySandbox(state.rawBuf);
    });
    $('stCorrBtn').addEventListener('click', async () => {
      state.cfg.smart_correction = !state.cfg.smart_correction;
      await saveConfig(state.cfg, true);
      if (state.rawBuf) await querySandbox(state.rawBuf);
    });

    const togglePriv = async () => {
      const res = await api('/api/privacy/toggle', 'POST', {});
      state.cfg = res.config;
      state.privacyReport = res.privacy_report;
      syncAllUI();
      toast(state.cfg.privacy.privacy_mode ? t('toast_priv_on') : t('toast_priv_off'));
    };
    $('btnQuickPrivacy').addEventListener('click', togglePriv);
    $('stPrivacyIcon').addEventListener('click', togglePriv);
    $('btnTogglePrivacyBig').addEventListener('click', togglePriv);

    // Sandbox editor & demo buttons
    $('sandboxEditor').addEventListener('keydown', handleSandboxKeyDown);
    $('sandboxEditor').addEventListener('keyup', handleSandboxKeyUp);
    $('btnPrevPage').addEventListener('click', () => { state.page = Math.max(0, state.page - 1); state.selected = 0; renderCandidates(); });
    $('btnNextPage').addEventListener('click', () => {
      const ps = state.cfg.theme.candidate_count || 7;
      state.page = Math.min(Math.max(0, Math.ceil(state.candidates.length / ps) - 1), state.page + 1);
      state.selected = 0; renderCandidates();
    });
    $('btnClearEditor').addEventListener('click', async () => {
      $('sandboxEditor').value = '';
      state.lastCommitted = '';
      await querySandbox('');
      renderAssociations([]);
    });
    $('btnInjectEditor').addEventListener('click', async () => {
      const txt = $('sandboxEditor').value;
      if (!txt) return toast(t('toast_empty_editor'));
      await api('/api/ime/inject', 'POST', { text: txt });
      toast(t('toast_pushed_tsf'));
    });

    document.querySelectorAll('.demo-chip').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const mode = btn.dataset.mode;
        if (mode && state.cfg.input_mode !== mode) {
          state.cfg.input_mode = mode;
          state.cfg.chinese_mode = true;
          await saveConfig(state.cfg, true);
        }
        await querySandbox(btn.dataset.demo);
        $('sandboxEditor').focus();
      });
    });

    // Handwriting controls
    $('btnHwUndo').addEventListener('click', async () => {
      state.hwStrokes.pop();
      redrawHwCanvas();
      await recognizeHandwriting();
    });
    $('btnHwClear').addEventListener('click', async () => {
      state.hwStrokes = [];
      state.hwLastRes = null;
      redrawHwCanvas();
      renderHandwritingInfo();
    });
    $('btnHwSend').addEventListener('click', async () => {
      const txt = $('hwOutputText').value;
      if (!txt) return;
      insertIntoSandbox(txt);
      await api('/api/ime/inject', 'POST', { text: txt });
      $('hwOutputText').value = '';
      toast(t('toast_pushed_tsf'));
    });

    // Voice controls
    $('btnVoiceToggle').addEventListener('click', toggleVoiceRecognition);
    $('btnWinDictation').addEventListener('click', async () => {
      await api('/api/voice/win_dictation', 'POST', {});
    });
    $('btnVoiceClean').addEventListener('click', async () => {
      const res = await api('/api/voice/postprocess', 'POST', { text: $('voiceTranscript').value, inject: false });
      $('voiceTranscript').value = res.text;
      toast(t('toast_voice_cleaned'));
    });
    $('btnVoiceCommit').addEventListener('click', async () => {
      const raw = $('voiceTranscript').value.trim();
      if (!raw) return;
      const res = await api('/api/voice/postprocess', 'POST', { text: raw, inject: true });
      insertIntoSandbox(res.text);
      $('voiceTranscript').value = '';
      toast(t('toast_voice_committed'));
    });
    $('btnSaveVoiceCfg').addEventListener('click', async () => {
      state.cfg.voice.auto_punctuation = $('chkVoiceAutoPunc').checked;
      state.cfg.voice.whisper_endpoint = $('whisperEndpoint').value.trim();
      await saveConfig(state.cfg);
    });

    // Emoji search
    $('emojiSearch').addEventListener('input', async (e) => {
      const q = e.target.value.trim();
      if (!q) return renderEmojiGrid();
      const res = await api('/api/emoji/search?q=' + encodeURIComponent(q));
      renderEmojiGrid(res.items || []);
    });

    // Clipboard controls
    $('clipSearch').addEventListener('input', (e) => refreshClipboard(e.target.value));
    $('btnClipAdd').addEventListener('click', async () => {
      const txt = $('clipManualInput').value.trim();
      if (!txt) return;
      const res = await api('/api/clipboard/record', 'POST', { text: txt, source: 'JOVQO' });
      $('clipManualInput').value = '';
      toast(res.recorded ? t('toast_clip_added') : t('toast_clip_blocked'));
      refreshClipboard($('clipSearch').value);
    });
    $('btnClipClear').addEventListener('click', async () => {
      await api('/api/clipboard/clear', 'POST', { include_pinned: false });
      refreshClipboard();
      toast(t('toast_clip_cleared'));
    });

    // Quick Phrases add
    $('btnAddPhrase').addEventListener('click', async () => {
      const trig = $('qpTrigger').value.trim().toLowerCase();
      const content = $('qpContent').value.trim();
      const cat = $('qpCategory').value.trim() || t('qp_cat_default');
      if (!trig || !content) return;
      state.cfg.quick_phrases.push({
        id: 'qp-' + Date.now(),
        trigger: trig,
        content,
        category: cat,
        dynamic: content.includes('{{'),
        enabled: true,
      });
      $('qpTrigger').value = '';
      $('qpContent').value = '';
      await saveConfig(state.cfg);
    });

    // Engine & Fuzzy save
    $('shuangpinSelect').addEventListener('change', (e) => renderShuangpinKeymap(e.target.value));
    $('btnSaveEngine').addEventListener('click', async () => {
      const selMode = document.querySelector('input[name="inputMode"]:checked');
      if (selMode) state.cfg.input_mode = selMode.value;
      state.cfg.shuangpin_scheme = $('shuangpinSelect').value;
      state.cfg.mixed_english = $('chkMixedEnglish').checked;
      state.cfg.smart_correction = $('chkSmartCorrection').checked;
      state.cfg.smart_association = $('chkSmartAssociation').checked;
      state.cfg.emoji_trigger = $('chkEmojiTrigger').checked;
      state.cfg.full_width_punc = $('chkFullWidthPunc').checked;
      state.cfg.fuzzy.enabled = $('chkFuzzyMaster').checked;
      document.querySelectorAll('#fuzzyGrid input[data-fuzzy]').forEach((cb) => {
        state.cfg.fuzzy[cb.dataset.fuzzy] = cb.checked;
      });
      await saveConfig(state.cfg);
    });

    // Auto-Start Optional Enable / One-Click Revoke & Cleanup / Live Verify
    $('btnAsEnable').addEventListener('click', async () => {
      const res = await api('/api/autostart', 'POST', { enable: true });
      state.cfg = res.config;
      state.autostart = res.autostart;
      syncAllUI();
      toast(t('toast_as_enabled'));
    });
    $('btnAsRevoke').addEventListener('click', async () => {
      const res = await api('/api/autostart', 'POST', { enable: false });
      state.cfg = res.config;
      state.autostart = res.autostart;
      syncAllUI();
      toast(t('toast_as_revoked'));
    });
    $('btnAsVerify').addEventListener('click', async () => {
      await refreshAutoStartStatus();
      toast(t('toast_as_verified'));
    });

    // Offline Packs save
    $('btnSaveOfflinePacks').addEventListener('click', async () => {
      const packs = [];
      document.querySelectorAll('#cloudPackList input[data-pack]:checked').forEach((cb) => packs.push(cb.dataset.pack));
      state.cfg.cloud.active_packs = packs;
      await saveConfig(state.cfg);
    });

    const btnCheckUpdate = $('btnCheckUpdate');
    if (btnCheckUpdate) btnCheckUpdate.addEventListener('click', checkForUpdate);
    const btnApplyUpdate = $('btnApplyUpdate');
    if (btnApplyUpdate) btnApplyUpdate.addEventListener('click', applyUpdate);
    const btnCancelUpdate = $('btnCancelUpdate');
    if (btnCancelUpdate) btnCancelUpdate.addEventListener('click', cancelUpdate);
    renderOTA();
    $('chkDictUpdate').addEventListener('change', async (e) => { state.cfg.dict_update = state.cfg.dict_update || {}; state.cfg.dict_update.enabled = e.target.checked; await saveConfig(state.cfg, true); });

    // Strictly Opt-In Online Cloud Enable / Immediate Disable
    $('btnCloudEnable').addEventListener('click', async () => {
      const provider = $('cloudProvider').value;
      const consented = $('chkCloudConsent').checked;
      if (!consented || provider === 'local_packs') {
        return toast(t('toast_cloud_need_consent'));
      }
      state.cfg.cloud.enabled = true;
      state.cfg.cloud.online_consent = true;
      state.cfg.cloud.provider = provider;
      state.cfg.cloud.custom_url = $('cloudCustomURL').value.trim();
      await saveConfig(state.cfg, true);
      toast(t('toast_cloud_enabled'));
    });
    $('btnCloudDisable').addEventListener('click', async () => {
      state.cfg.cloud.enabled = false;
      state.cfg.cloud.online_consent = false;
      state.cfg.cloud.provider = 'local_packs';
      await saveConfig(state.cfg, true);
      toast(t('toast_cloud_disabled'));
    });

    // Reset to Factory Defaults (Cloud OFF, OnlineConsent OFF, Auto-Start Revoked)
    $('btnResetDefaults').addEventListener('click', async () => {
      const res = await api('/api/config/reset', 'POST', {});
      state.cfg = res.config;
      state.cloudPacks = res.cloud_packs || state.cloudPacks;
      state.cloudOutboundCalls = res.cloud_outbound_calls || 0;
      state.autostart = res.autostart || state.autostart;
      state.privacyReport = res.privacy_report || state.privacyReport;
      applyThemeToDOM(state.cfg.theme);
      syncAllUI();
      toast(t('toast_reset'));
    });

    // Custom Dict Import
    $('btnImportCustomDict').addEventListener('click', async () => {
      const txt = $('customDictText').value.trim();
      if (!txt) return;
      const res = await api('/api/dict/import_text', 'POST', { text: txt });
      state.stats = res.stats;
      $('customDictText').value = '';
      syncAllUI();
      toast(t('toast_saved'));
    });

    // Encrypted Sync
    $('btnExportBundle').addEventListener('click', async () => {
      try {
        const res = await api('/api/sync/export', 'POST', { passphrase: $('syncPassphrase').value });
        const bin = Uint8Array.from(atob(res.data_b64), (c) => c.charCodeAt(0));
        const blob = new Blob([bin], { type: 'application/octet-stream' });
        const a = document.createElement('a');
        a.href = URL.createObjectURL(blob);
        a.download = res.filename;
        a.click();
        $('syncStatusMsg').textContent = `${res.filename} (${res.byte_count} bytes, AES-256-GCM: ${res.encrypted})`;
        toast(t('toast_saved'));
      } catch (err) {
        toast(err.message);
      }
    });

    $('fileImportBundle').addEventListener('change', async (e) => {
      const file = e.target.files && e.target.files[0];
      if (!file) return;
      try {
        const buf = await file.arrayBuffer();
        const bytes = new Uint8Array(buf);
        let binary = '';
        for (let i = 0; i < bytes.length; i++) binary += String.fromCharCode(bytes[i]);
        const res = await api('/api/sync/import', 'POST', {
          data_b64: btoa(binary),
          passphrase: $('syncPassphrase').value,
        });
        state.cfg = res.config;
        state.stats = res.stats;
        syncAllUI();
        $('syncStatusMsg').textContent = res.result.message;
        toast(t('toast_saved'));
      } catch (err) {
        $('syncStatusMsg').textContent = err.message;
        toast(err.message);
      }
      e.target.value = '';
    });

    $('btnSyncFolder').addEventListener('click', async () => {
      try {
        const res = await api('/api/sync/folder', 'POST', {
          folder: $('syncFolderInput').value.trim(),
          passphrase: $('syncPassphrase').value,
        });
        state.cfg = res.config;
        state.stats = res.stats;
        syncAllUI();
        $('syncStatusMsg').textContent = res.result.message;
        toast(t('toast_saved'));
      } catch (err) {
        $('syncStatusMsg').textContent = err.message;
        toast(err.message);
      }
    });

    $('btnSyncWebDAV').addEventListener('click', async () => {
      try {
        state.cfg.sync.webdav_url = $('webdavUrl').value.trim();
        state.cfg.sync.webdav_user = $('webdavUser').value.trim();
        state.cfg.sync.webdav_pass = $('webdavPass').value;
        await saveConfig(state.cfg, true);
        const res = await api('/api/sync/webdav', 'POST', { passphrase: $('syncPassphrase').value });
        state.cfg = res.config;
        state.stats = res.stats;
        state.privacyReport = res.privacy_report;
        syncAllUI();
        $('syncStatusMsg').textContent = res.result.message;
        toast(t('toast_saved'));
      } catch (err) {
        $('syncStatusMsg').textContent = err.message;
        await refreshPrivacyReport();
        toast(err.message);
      }
    });

    // Theme Live Preview & Save
    document.querySelectorAll('#themePresetGrid .preset-card').forEach((btn) => {
      btn.addEventListener('click', () => {
        state.cfg.theme.preset = btn.dataset.preset;
        document.querySelectorAll('#themePresetGrid .preset-card').forEach((c) => c.classList.toggle('active', c === btn));
        applyThemeToDOM(state.cfg.theme);
      });
    });
    $('rngOpacity').addEventListener('input', (e) => {
      $('valOpacity').textContent = e.target.value + '%';
      state.cfg.theme.glass_opacity = Number(e.target.value) / 100;
      applyThemeToDOM(state.cfg.theme);
    });
    $('rngBlur').addEventListener('input', (e) => {
      $('valBlur').textContent = e.target.value + 'px';
      state.cfg.theme.blur_radius = Number(e.target.value);
      applyThemeToDOM(state.cfg.theme);
    });
    $('rngFont').addEventListener('input', (e) => {
      $('valFont').textContent = e.target.value + 'px';
      state.cfg.theme.font_size = Number(e.target.value);
      applyThemeToDOM(state.cfg.theme);
    });
    $('rngCount').addEventListener('input', (e) => {
      $('valCount').textContent = `${e.target.value} ${t('count_unit')}`;
      state.cfg.theme.candidate_count = Number(e.target.value);
    });
    $('selLayout').addEventListener('change', (e) => {
      state.cfg.theme.candidate_layout = e.target.value;
      applyThemeToDOM(state.cfg.theme);
    });
    $('chkLiquidGlow').addEventListener('change', (e) => {
      state.cfg.theme.liquid_glow = e.target.checked;
      applyThemeToDOM(state.cfg.theme);
    });
    $('btnSaveTheme').addEventListener('click', () => saveConfig(state.cfg));

    // Privacy policy save & wipe
    $('btnSavePrivacy').addEventListener('click', async () => {
      state.cfg.privacy.pause_learning_in_priv = $('chkPauseLearn').checked;
      state.cfg.privacy.pause_clip_in_priv = $('chkPauseClip').checked;
      state.cfg.privacy.block_network_in_priv = $('chkBlockNet').checked;
      state.cfg.privacy.filter_sensitive_clip = $('chkFilterSecret').checked;
      await saveConfig(state.cfg);
    });
    $('btnWipeHistory').addEventListener('click', async () => {
      const res = await api('/api/dict/clear_history', 'POST', {});
      state.stats = res.stats;
      syncAllUI();
      toast(t('toast_wiped'));
    });
  }

  document.addEventListener('DOMContentLoaded', init);
})();
