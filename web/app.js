'use strict';
const $ = id => document.getElementById(id);
const BASE = '/proof';
const maxFileSize = 64 * 1024 * 1024;
const validDigest = /^0x[0-9a-f]{64}$/;
const translations = {
  en: {
    heading: 'Check a file', intro: 'Your file stays on your device. Only its fingerprint is checked.',
    context: 'Choose the original file to compare it with this link.',
    drop: 'Drop a file here', choose: 'or choose a file', fileHelp: 'Any format · up to 64 MB',
    copyLink: 'Copy link', register: 'Register fingerprint', refresh: 'Check again',
    alpha: 'Test network: records may be lost if it is reset.', technical: 'Technical details',
    fingerprint: 'File fingerprint (SHA-256)', target: 'Fingerprint in the link', network: 'Network',
    time: 'Registered', block: 'Block number', transaction: 'Transaction', blockHash: 'Block hash',
    contract: 'Contract', signer: 'Application signer', proofLink: 'Proof link',
    mechanism: 'SHA-256 is calculated in your browser. Only the fingerprint is sent, never the file or its name. The independent application backend signs registrations; reads use the public BaaS API.',
    limits: 'A record shows a fingerprint and a network block time. It does not establish ownership, authorship, originality, accuracy or legal validity. Block time is not an independent trusted timestamp.',
    budget: 'Shared daily limit: {limit} new registrations; {remaining} remaining. Resets at 00:00 UTC. Existing-record checks do not use this allowance.',
    registered: 'Record found', registeredDescription: 'This file’s fingerprint is registered.',
    linked: 'Record found for this link', linkedDescription: 'Choose a file to check whether it matches.',
    matched: 'File matches', matchedDescription: 'Its fingerprint matches the registered record in this link.',
    absent: 'No record yet', absentDescription: 'You can register this file’s fingerprint.',
    linkedAbsent: 'No record found for this link. Choose the original file to continue.',
    pending: 'Registration in progress', pendingDescription: 'Waiting for confirmation. Usually up to 3 minutes.',
    uncertain: 'Checking registration', uncertainDescription: 'The outcome is not yet known. Do not submit again.',
    reverted: 'Registration unsuccessful', revertedDescription: 'The record was not saved. No automatic retry.',
    inconsistent: 'Record could not be confirmed', inconsistentDescription: 'The returned data does not agree. Check again later.',
    unknown: 'Unknown result', unknownDescription: 'Check again later.',
    mismatch: 'File does not match', mismatchDescription: 'This is not the file described by the link.',
    hashing: 'Reading file…', checking: 'Checking…', sending: 'Registering…',
    tooLarge: 'File is too large', tooLargeDescription: 'Choose a file no larger than 64 MB.',
    crypto: 'Secure file reading unavailable', cryptoDescription: 'Open this application over HTTPS in a supported browser.',
    readError: 'Could not read the file', readErrorDescription: 'Choose the file again.',
    lookupError: 'Could not check the record', lookupErrorDescription: 'This does not mean the record is absent. Try checking again.',
    sendError: 'Registration needs checking', sendErrorDescription: 'It may already have been sent. Check the result; do not submit again.',
    unavailable: 'Application unavailable', unavailableDescription: 'Try checking again later.',
    invalid: 'Invalid proof link', invalidDescription: 'Check the link and open it again.',
    quota: 'Today’s registration limit has been reached. New registrations resume at 00:00 UTC. Existing records can still be checked.',
    rate: 'Too many requests. Wait a minute before checking again.',
    timeout: 'The request timed out. Check the result; do not submit again.',
    paused: 'Automatic checking paused after 5 minutes. Registration may still complete. Use “Check again”.',
    copied: 'Link copied. The recipient also needs the original file.',
    copyManual: 'Copy the selected link.',
    saved: 'Registered: {time}', size: '{size} MB', error: 'Diagnostic',
  },
  ru: {
    heading: 'Проверьте файл', intro: 'Файл остаётся на вашем устройстве. Проверяется только его отпечаток.',
    context: 'Выберите оригинальный файл, чтобы сравнить его с записью по ссылке.',
    drop: 'Перетащите файл сюда', choose: 'или выберите файл', fileHelp: 'Любой формат · до 64 МБ',
    copyLink: 'Скопировать ссылку', register: 'Зарегистрировать отпечаток', refresh: 'Проверить ещё раз',
    alpha: 'Тестовая сеть: записи могут быть утрачены при её сбросе.', technical: 'Технические сведения',
    fingerprint: 'Отпечаток файла (SHA-256)', target: 'Отпечаток в ссылке', network: 'Сеть',
    time: 'Зарегистрирован', block: 'Номер блока', transaction: 'Транзакция', blockHash: 'Хеш блока',
    contract: 'Контракт', signer: 'Подписант приложения', proofLink: 'Ссылка на запись',
    mechanism: 'SHA-256 вычисляется в браузере. Отправляется только отпечаток, без файла и его имени. Регистрации подписывает независимый backend приложения; чтение идёт через публичный BaaS API.',
    limits: 'Запись показывает отпечаток и сетевое время блока. Она не подтверждает владение, авторство, оригинальность, достоверность или юридическую силу. Время блока — не независимая доверенная отметка времени.',
    budget: 'Общий суточный лимит: {limit} новых регистраций; осталось {remaining}. Обновление в 00:00 UTC. Проверки существующих записей этот лимит не расходуют.',
    registered: 'Запись найдена', registeredDescription: 'Отпечаток этого файла зарегистрирован.',
    linked: 'Запись по ссылке найдена', linkedDescription: 'Выберите файл, чтобы проверить совпадение.',
    matched: 'Файл совпадает', matchedDescription: 'Его отпечаток совпадает с зарегистрированной записью по ссылке.',
    absent: 'Записи пока нет', absentDescription: 'Можно зарегистрировать отпечаток этого файла.',
    linkedAbsent: 'Запись по ссылке не найдена. Выберите оригинальный файл, чтобы продолжить.',
    pending: 'Регистрация выполняется', pendingDescription: 'Ожидаем подтверждения. Обычно до 3 минут.',
    uncertain: 'Проверяем регистрацию', uncertainDescription: 'Результат пока неизвестен. Не отправляйте повторно.',
    reverted: 'Регистрация не удалась', revertedDescription: 'Запись не сохранена. Автоматического повтора нет.',
    inconsistent: 'Не удалось подтвердить запись', inconsistentDescription: 'Полученные данные не совпадают. Проверьте позже.',
    unknown: 'Неизвестный результат', unknownDescription: 'Проверьте позже.',
    mismatch: 'Файл не совпадает', mismatchDescription: 'Это не тот файл, который указан в ссылке.',
    hashing: 'Читаем файл…', checking: 'Проверяем…', sending: 'Регистрируем…',
    tooLarge: 'Файл слишком большой', tooLargeDescription: 'Выберите файл размером не более 64 МБ.',
    crypto: 'Безопасное чтение файла недоступно', cryptoDescription: 'Откройте приложение по HTTPS в поддерживаемом браузере.',
    readError: 'Не удалось прочитать файл', readErrorDescription: 'Выберите файл ещё раз.',
    lookupError: 'Не удалось проверить запись', lookupErrorDescription: 'Это не означает, что записи нет. Повторите проверку.',
    sendError: 'Нужно проверить регистрацию', sendErrorDescription: 'Она уже могла быть отправлена. Проверьте результат, не отправляйте повторно.',
    unavailable: 'Приложение недоступно', unavailableDescription: 'Повторите проверку позже.',
    invalid: 'Некорректная ссылка', invalidDescription: 'Проверьте ссылку и откройте её снова.',
    quota: 'Суточный лимит регистраций исчерпан. Новые регистрации — после 00:00 UTC. Проверка существующих записей доступна.',
    rate: 'Слишком много запросов. Подождите минуту перед новой проверкой.',
    timeout: 'Время запроса истекло. Проверьте результат, не отправляйте повторно.',
    paused: 'Автопроверка приостановлена через 5 минут. Регистрация ещё может завершиться. Нажмите «Проверить ещё раз».',
    copied: 'Ссылка скопирована. Получателю также нужен оригинальный файл.',
    copyManual: 'Скопируйте выделенную ссылку.',
    saved: 'Зарегистрирован: {time}', size: '{size} МБ', error: 'Диагностика',
  },
};
let language = 'en';
try { if (localStorage.getItem('proof-language') === 'ru') language = 'ru'; } catch {}
let digest = '', target = '', epoch = 0, timer = null;
let ready = false, busy = false, remaining = 0, dailyLimit = 10, pollStarted = 0, lastProof = null;
let selectedFile = null, state = '', note = '', diagnostic = '', config = null;
const submitted = new Set();
function t(key, values = {}) {
  return translations[language][key].replace(/\{(\w+)\}/g, (_, name) => values[name]);
}
function invalidate() {
  epoch++;
  clearTimeout(timer);
  busy = false;
  return epoch;
}
function dateText(timestamp) {
  return new Date(timestamp * 1000).toLocaleString(language === 'ru' ? 'ru-RU' : 'en-GB', { timeZone: 'UTC' }) + ' UTC';
}
function shareLink(d) { return `${location.origin}${BASE}/p/${d}`; }
function buttonState() {
  const canRegister = lastProof?.status === 'absent' && state === 'absent' && !!digest && (!target || digest === target) && !submitted.has(digest);
  $('action').hidden = !canRegister;
  $('action').disabled = !ready || busy || remaining < 1 || !canRegister;
  $('action').textContent = t('register');
  $('share').hidden = lastProof?.status !== 'registered' || !['registered', 'linked', 'matched'].includes(state);
  $('refresh').hidden = !['lookupError', 'sendError', 'pending', 'uncertain', 'reverted', 'inconsistent', 'unknown', 'unavailable'].includes(state) && !(state === 'absent' && submitted.has(digest));
  $('refresh').disabled = busy;
}
function draw() {
  document.documentElement.lang = language;
  document.querySelectorAll('[data-i18n]').forEach(el => { el.textContent = t(el.dataset.i18n); });
  document.querySelector('meta[name="description"]').content = t('intro');
  $('language').textContent = language === 'en' ? 'RU' : 'EN';
  $('language').lang = language === 'en' ? 'ru' : 'en';
  $('language').setAttribute('aria-label', language === 'en' ? 'Switch to Russian' : 'Переключить на английский');
  $('file-title').textContent = selectedFile ? selectedFile.name : t('drop');
  $('file-subtitle').textContent = selectedFile ? t('size', { size: (selectedFile.size / 1024 / 1024).toLocaleString(language, { maximumFractionDigits: 2 }) }) : t('choose');
  $('proof-context').hidden = !target;
  $('target-row').hidden = !target;
  $('target-digest').textContent = target || '—';
  $('digest').textContent = digest || '—';
  $('result').hidden = !state;
  $('proof-status').textContent = state ? t(state) : '';
  let description = '';
  if (state && translations[language][state + 'Description']) description = t(state + 'Description');
  if (state === 'absent') description = !digest ? t('linkedAbsent') : remaining < 1 ? t('quota') : submitted.has(digest) ? t('sendErrorDescription') : description;
  $('proof-description').textContent = description;
  $('result').className = ['registered', 'matched', 'linked'].includes(state) ? 'registered' : ['mismatch', 'tooLarge', 'crypto', 'readError', 'lookupError', 'sendError', 'inconsistent', 'reverted', 'invalid', 'unavailable'].includes(state) ? 'error' : '';
  const p = lastProof;
  const time = p?.timestamp ? dateText(p.timestamp) : '—';
  $('registered-time').textContent = p?.status === 'registered' && ['registered', 'matched', 'linked'].includes(state) ? t('saved', { time }) : '';
  $('proof-time').textContent = time;
  $('proof-block').textContent = p?.block ? `#${p.block.toLocaleString(language)}` : '—';
  $('proof-tx').textContent = p?.txHash || '—';
  $('block-hash').textContent = p?.blockHash || '—';
  $('contract').textContent = config?.contract || p?.contract || '—';
  $('wallet').textContent = config?.wallet || '—';
  $('budget-note').textContent = config ? t('budget', { limit: dailyLimit, remaining }) : '';
  $('message').textContent = note ? t(note) : '';
  $('error-detail').hidden = !diagnostic;
  $('error-detail').textContent = diagnostic ? `${t('error')}: ${diagnostic}` : '';
  $('share-url').setAttribute('aria-label', t('proofLink'));
  buttonState();
}
function show(next, nextNote = '', error = '') {
  state = next; note = nextNote; diagnostic = error;
  if (!['registered', 'linked', 'matched'].includes(state)) $('share-url').hidden = true;
  draw();
}
async function api(path, options) {
  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 105000);
  try {
    const response = await fetch(path, { ...options, signal: controller.signal, cache: 'no-store', credentials: 'same-origin' });
    const body = await response.json();
    if (!response.ok) {
      const error = new Error(body.error || `HTTP ${response.status}`);
      error.note = response.status === 429 ? /суточн/.test(body.error || '') ? 'quota' : 'rate' : '';
      throw error;
    }
    return body;
  } catch (error) {
    if (error.name === 'AbortError') error.note = 'timeout';
    throw error;
  } finally { clearTimeout(timeout); }
}
async function refreshBudget() {
  const c = await api(BASE + '/api/config');
  config = c; remaining = c.remaining; dailyLimit = c.dailyLimit; ready = true;
  return c;
}
function render(p) {
  lastProof = p;
  const next = p.status === 'registered' ? target ? digest === target ? 'matched' : 'linked' : 'registered' : translations.en[p.status] ? p.status : 'unknown';
  show(next);
}
function schedule(d, currentEpoch) {
  if (!['pending', 'uncertain'].includes(lastProof?.status)) return;
  if (Date.now() - pollStarted > 5 * 60 * 1000) {
    note = 'paused'; draw(); return;
  }
  timer = setTimeout(() => lookup(d, currentEpoch, true), 15000);
}
async function lookup(d, currentEpoch, poll = false) {
  try {
    await refreshBudget();
    const p = await api(`${BASE}/api/proofs/${d}`);
    if (currentEpoch !== epoch) return;
    render(p); schedule(d, currentEpoch);
  } catch (error) {
    if (currentEpoch !== epoch) return;
    lastProof = null;
    show('lookupError', error.note || '', error.message);
    if (poll && Date.now() - pollStarted < 5 * 60 * 1000) timer = setTimeout(() => lookup(d, currentEpoch, true), 30000);
  } finally {
    if (currentEpoch === epoch) { busy = false; draw(); }
  }
}
async function selectFile(file) {
  if (!file) return;
  const currentEpoch = invalidate();
  selectedFile = file; digest = ''; lastProof = null;
  $('share-url').hidden = true;
  if (file.size > maxFileSize) { show('tooLarge'); return; }
  if (!globalThis.crypto?.subtle) { show('crypto'); return; }
  busy = true; show('hashing');
  try {
    const hash = await crypto.subtle.digest('SHA-256', await file.arrayBuffer());
    if (currentEpoch !== epoch) return;
    digest = '0x' + Array.from(new Uint8Array(hash), b => b.toString(16).padStart(2, '0')).join('');
    if (target && target !== digest) { show('mismatch'); return; }
    show('checking'); pollStarted = Date.now();
    await lookup(digest, currentEpoch);
  } catch (error) {
    if (currentEpoch === epoch) show('readError', '', error.message);
  } finally {
    if (currentEpoch === epoch) { busy = false; draw(); }
  }
}
$('language').addEventListener('click', () => {
  language = language === 'en' ? 'ru' : 'en';
  try { localStorage.setItem('proof-language', language); } catch {}
  draw();
});
$('file').addEventListener('change', event => {
  const file = event.target.files[0];
  event.target.value = ''; // Allow selecting the same file again after a read error.
  selectFile(file);
});
for (const name of ['dragover', 'dragenter']) $('dropzone').addEventListener(name, event => { event.preventDefault(); $('dropzone').classList.add('dragover'); });
for (const name of ['dragleave', 'drop']) $('dropzone').addEventListener(name, event => { event.preventDefault(); $('dropzone').classList.remove('dragover'); });
$('dropzone').addEventListener('drop', event => selectFile(event.dataTransfer.files[0]));
window.addEventListener('dragover', event => event.preventDefault());
window.addEventListener('drop', event => event.preventDefault());
$('action').addEventListener('click', async () => {
  if (busy || !ready || !digest || remaining < 1 || state !== 'absent' || lastProof?.status !== 'absent' || submitted.has(digest) || target && target !== digest) return;
  const d = digest, currentEpoch = invalidate();
  submitted.add(d); busy = true; pollStarted = Date.now(); show('sending');
  try {
    const p = await api(`${BASE}/api/proofs/${d}`, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Proof-Request': '1' }, body: '{}' });
    await refreshBudget().catch(() => { remaining = Math.max(0, remaining - 1); });
    if (currentEpoch !== epoch) return;
    render(p); schedule(d, currentEpoch);
  } catch (error) {
    if (currentEpoch === epoch) show('sendError', error.note || '', error.message);
  } finally {
    if (currentEpoch === epoch) { busy = false; draw(); }
  }
});
$('refresh').addEventListener('click', async () => {
  if (busy) return;
  const d = target || digest, currentEpoch = invalidate();
  busy = true; show('checking'); pollStarted = Date.now();
  if (d) { await lookup(d, currentEpoch); return; }
  try { await refreshBudget(); if (currentEpoch === epoch) show(''); }
  catch (error) { if (currentEpoch === epoch) show('unavailable', error.note || '', error.message); }
  finally { if (currentEpoch === epoch) { busy = false; draw(); } }
});
$('share').addEventListener('click', async () => {
  if (lastProof?.status !== 'registered' || !['registered', 'linked', 'matched'].includes(state)) return;
  const currentEpoch = epoch;
  const link = shareLink(lastProof.digest);
  $('share-url').value = link;
  try {
    await navigator.clipboard.writeText(link);
    if (currentEpoch === epoch) { note = 'copied'; draw(); }
  } catch {
    if (currentEpoch !== epoch) return;
    $('share-url').hidden = false; $('share-url').focus(); $('share-url').select();
    note = 'copyManual'; draw();
  }
});
window.addEventListener('pagehide', () => clearTimeout(timer));
(async function boot() {
  if (location.pathname.startsWith(BASE + '/p/')) {
    target = location.pathname.slice((BASE + '/p/').length).toLowerCase();
    if (!validDigest.test(target) || /^0x0{64}$/.test(target)) { show('invalid'); return; }
  }
  const currentEpoch = epoch;
  draw();
  try {
    await refreshBudget();
    if (currentEpoch !== epoch) return;
    if (target) { busy = true; pollStarted = Date.now(); show('checking'); await lookup(target, currentEpoch); }
  } catch (error) {
    if (currentEpoch === epoch) show('unavailable', error.note || '', error.message);
  } finally { if (currentEpoch === epoch) { busy = false; draw(); } }
})();
