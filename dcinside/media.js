(async () => {
  const root = document.querySelector('.thum-txt');
  if (!root) return {errors: ['본문 없음']};
  const deadline = Date.now() + 30000;
  const errors = [];
  const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
  const wait = async (check, until = deadline) => {
    while (!check()) {
      if (Date.now() >= until) throw new Error('로딩 시간 초과');
      await sleep(50);
    }
  };
  const lazySource = el => el.dataset.original || el.dataset.src || el.dataset.lazySrc;
  const setSource = el => {
    const src = lazySource(el);
    if (src && el.getAttribute('src') !== src) el.setAttribute('src', src);
    const srcset = el.dataset.srcset;
    if (srcset) el.setAttribute('srcset', srcset);
    el.classList.remove('lazy');
  };
  // canvas는 화면 밖에 있어도 디코딩한 픽셀을 유지한다. 원래 요소의 레이아웃도 보존한다.
  const freeze = (element, frame, width, height, kind) => {
    const rect = element.getBoundingClientRect();
    const ratio = Math.min(1, (rect.width || width) * devicePixelRatio / width);
    const canvas = document.createElement('canvas');
    canvas.width = Math.max(1, Math.round(width * ratio));
    canvas.height = Math.max(1, Math.round(height * ratio));
    const style = getComputedStyle(element);
    for (const property of style) canvas.style.setProperty(property, style.getPropertyValue(property));
    canvas.dataset.captureMedia = kind;
    const ctx = canvas.getContext('2d');
    if (!ctx) throw new Error('프레임 저장 실패');
    ctx.drawImage(frame, 0, 0, canvas.width, canvas.height);
    element.replaceWith(canvas);
  };
  const imageReady = async img => {
    await wait(() => img.complete);
    if (!img.naturalWidth || !img.naturalHeight) throw new Error('이미지 로딩 실패');
    // complete만으로는 실패한 이미지와 디코딩 전 이미지를 구분할 수 없다.
    let decoded = false, failure;
    img.decode().then(() => { decoded = true; }, e => { failure = e; decoded = true; });
    await wait(() => decoded);
    if (failure) throw new Error('이미지 디코딩 실패');
  };
  for (const source of root.querySelectorAll('picture source')) setSource(source);
  const media = [...root.querySelectorAll('img, video')].filter(el =>
    el.getClientRects().length && getComputedStyle(el).visibility !== 'hidden');
  // 모든 이미지의 lazy load를 먼저 해제해 페이지 아래쪽 이미지도 동시에 준비한다.
  for (const el of media) {
    setSource(el);
    if (el.tagName === 'IMG') el.loading = 'eager';
  }
  let next = 0;
  const worker = async () => {
    while (next < media.length) {
      const index = next++;
      const el = media[index];
      const kind = el.tagName === 'VIDEO' ? 'video' : 'image';
      try {
        if (kind === 'image') {
          await imageReady(el);
          freeze(el, el, el.naturalWidth, el.naturalHeight, kind);
        } else {
          el.muted = true;
          el.playsInline = true;
          el.preload = 'auto';
          el.pause();
          let changed = false;
          for (const source of el.querySelectorAll('source')) {
            if (lazySource(source)) { setSource(source); changed = true; }
          }
          // 일부 사이트는 화면에 들어온 영상만 로드한다.
          el.scrollIntoView({block: 'center', behavior: 'instant'});
          if (changed || el.readyState < 2) el.load();
          try {
            if (!el.currentSrc && !el.getAttribute('src') && !el.querySelector('source[src]')) {
              throw new Error('영상 주소 없음');
            }
            await wait(() => {
              if (el.error) throw new Error('영상 로딩 실패 (코드 ' + el.error.code + ')');
              return el.readyState >= 2 && el.videoWidth > 0 && el.videoHeight > 0;
            }, el.poster ? Math.min(deadline - 2000, Date.now() + 15000) : deadline);
            el.pause();
            freeze(el, el, el.videoWidth, el.videoHeight, kind);
          } catch (error) {
            // 원본 영상 재생이 불가능해도 실제 포스터가 있으면 정지 이미지로 남긴다.
            if (!el.poster) throw error;
            const poster = new Image();
            poster.src = el.poster;
            await imageReady(poster);
            freeze(el, poster, poster.naturalWidth, poster.naturalHeight, 'poster');
          }
        }
      } catch (error) {
        errors.push(kind + ' #' + (index + 1) + ': ' + error.message);
      }
    }
  };
  await Promise.all(Array.from({length: Math.min(4, media.length)}, worker));
  window.scrollTo({top: 0, behavior: 'instant'});
  await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
  return {errors};
})()
