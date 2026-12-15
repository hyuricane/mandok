if (!window.history.state || !window.history.state.__ajax) {
  window.history.replaceState({ ...(window.history.state || {}), __ajax: true }, '', window.location.href);
}

window.addEventListener('popstate', async (event) => {
  if (!event.state || !event.state.__ajax) {
    return;
  }
  event.stopImmediatePropagation();

  const page = document.getElementById('page');
  const bodyData = window.Alpine && typeof window.Alpine.$data === 'function'
    ? window.Alpine.$data(document.body)
    : null;
  if (!page || !bodyData || typeof bodyData.$ajax !== 'function') {
    window.location.reload();
    return;
  }

  try {
    await bodyData.$ajax(window.location.href, {
      target: 'page',
      sync: true,
      history: false,
    });
    const updatedPage = document.getElementById('page');
    if (updatedPage?.dataset.source) {
      const resolved = new URL(updatedPage.dataset.source, window.location.origin);
      if (resolved.pathname === '/login') {
        window.location.href = resolved.href;
      }
    }
  } catch {
    window.location.reload();
  }
}, true);

window.addEventListener('alpine:init', () => {
  Alpine.data('projectContentEdit', (project, format, value) => ({
    project,
    format,
    value,
    init() {
      window.initMonacoEditor('project-detail', this.format, 'docker-compose', this.value)
      this.$watch('format', async format => {
        await window.initMonacoEditor('project-detail', format, 'docker-compose')
      });
    },
    destroy() {
      window.disposeMonacoEditor?.();
    },
    submit() {
      console.log('project content edit submitted');
      const markers = window.monacoErrorMarkers()
      if (markers.length > 0) {
        return
      }
      const body = {
        format: this.format,
      }
      const editor = window.getMonacoEditor()
      if (editor) {
        body[this.format] = editor.getValue()
      }
      this.$ajax('/project/' + this.project + '/edit', {
        method: 'POST',
        body,
        target: 'page',
        sync: true,
        history: 'replace',
      })
    }
  }));
  Alpine.data('serviceContentEdit', (project, service, format, value) => ({
    project,
    service,
    format,
    value,
    init() {
      window.initMonacoEditor('service-detail', this.format, 'service', this.value)
      this.$watch('format', async format => {
        await window.initMonacoEditor('service-detail', format, 'service')
      });
    },
    destroy() {
      window.disposeMonacoEditor?.();
    },
    submit() {
      console.log('service content edit submitted');
      const markers = window.monacoErrorMarkers()
      if (markers.length > 0) {
        return
      }
      const body = {
        format: this.format,
      }
      const editor = window.getMonacoEditor()
      if (editor) {
        body[this.format] = editor.getValue()
      }
      this.$ajax('/project/' + this.project + '/service/' + this.service + '/edit', {
        method: 'POST',
        body,
        target: 'page',
        sync: true,
        history: 'replace',
      })
    }
  }))
})