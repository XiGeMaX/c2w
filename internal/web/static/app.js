(() => {
  "use strict";

  const page = document.body.dataset.page;
  const csrf = document.querySelector('meta[name="csrf-token"]')?.content || "";
  const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const liveRegion = document.getElementById("live-region");

  function announce(message) {
    if (!liveRegion) return;
    liveRegion.textContent = "";
    window.setTimeout(() => {
      liveRegion.textContent = message;
    }, 20);
  }

  function vibrate(duration = 8) {
    if (!reduceMotion && typeof navigator.vibrate === "function") {
      navigator.vibrate(duration);
    }
  }

  async function writeClipboard(text) {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return;
    }

    const fallback = document.createElement("textarea");
    fallback.value = text;
    fallback.setAttribute("readonly", "");
    fallback.style.position = "fixed";
    fallback.style.opacity = "0";
    document.body.append(fallback);
    fallback.select();
    const copied = document.execCommand("copy");
    fallback.remove();
    if (!copied) throw new Error("clipboard unavailable");
  }

  function readStoredAnchor(key, revisionId) {
    try {
      const raw = window.localStorage.getItem(key);
      if (!raw) return null;
      const value = JSON.parse(raw);
      if (
        value?.version !== 1 ||
        Number(value.revisionId) !== Number(revisionId) ||
        typeof value.anchorDate !== "string" ||
        typeof value.post !== "string" ||
        Number.isNaN(Number(value.phase))
      ) {
        window.localStorage.removeItem(key);
        return null;
      }
      return value;
    } catch {
      return null;
    }
  }

  function saveAnchor(key, value) {
    try {
      window.localStorage.setItem(key, JSON.stringify(value));
    } catch {
      // The current session still works when storage is unavailable.
    }
  }

  function removeAnchor(key) {
    try {
      window.localStorage.removeItem(key);
    } catch {
      // Storage can be unavailable in private browsing modes.
    }
  }

  async function preview(anchor) {
    const response = await fetch("/api/preview", {
      method: "POST",
      headers: {
        Accept: "application/json",
        "Content-Type": "application/json",
        "X-CSRF-Token": csrf,
      },
      body: JSON.stringify({
        revisionId: Number(anchor.revisionId),
        anchorDate: anchor.anchorDate,
        post: anchor.post,
      }),
    });

    const body = await response.json().catch(() => ({}));
    if (!response.ok) {
      const error = new Error(body.error || "班表暂时无法读取");
      error.status = response.status;
      throw error;
    }

    return body;
  }

  function initEmployee() {
    const app = document.getElementById("employee-app");
    if (!app || app.dataset.hasSchedule !== "true") return;

    const key = "dutyAttendanceAnchorV1";
    const revisionId = Number(app.dataset.revision);
    const anchorPanel = document.getElementById("anchor-panel");
    const schedulePanel = document.getElementById("schedule-panel");
    const anchorForm = document.getElementById("anchor-form");
    const dateInput = document.getElementById("anchor-date");
    const postSelect = document.getElementById("anchor-post");
    const submitButton = document.getElementById("anchor-submit");
    const shiftChip = document.getElementById("anchor-shift");
    const anchorError = document.getElementById("anchor-error");
    const scheduleError = document.getElementById("schedule-error");
    const calendar = document.getElementById("calendar-grid");
    const calendarShell = document.getElementById("calendar-shell");
    const anchorSummary = document.getElementById("anchor-summary");
    const previewMonth = document.getElementById("preview-month");
    const reanchorButton = document.getElementById("reanchor-button");
    const exportForm = document.getElementById("export-form");
    const exportDate = document.getElementById("export-anchor-date");
    const exportPost = document.getElementById("export-post");
    const copyButton = document.getElementById("copy-button");
    const exportButton = document.getElementById("export-button");
    const scheduleTitle = document.getElementById("schedule-title");
    let currentAttendance = null;

    if (
      !anchorPanel ||
      !schedulePanel ||
      !anchorForm ||
      !dateInput ||
      !postSelect ||
      !submitButton ||
      !shiftChip ||
      !anchorError ||
      !scheduleError ||
      !calendar ||
      !calendarShell ||
      !anchorSummary ||
      !previewMonth ||
      !reanchorButton ||
      !exportForm ||
      !exportDate ||
      !exportPost ||
      !copyButton ||
      !exportButton ||
      !scheduleTitle
    ) {
      return;
    }

    function selectedPost() {
      const option = postSelect.options[postSelect.selectedIndex];
      return option?.dataset.post || "";
    }

    function selectedLabel() {
      const option = postSelect.options[postSelect.selectedIndex];
      return option?.dataset.label || "";
    }

    function updateShiftChip() {
      const label = selectedLabel();
      shiftChip.className = "shift-chip";
      shiftChip.textContent = label;
      if (!label) return;

      shiftChip.classList.add("is-visible", shiftClass(label));
    }

    function updateAnchorState() {
      const hasDate = Boolean(dateInput.value);
      const hasPost = Boolean(postSelect.value && selectedPost());
      submitButton.disabled = !(hasDate && hasPost);

      anchorForm
        .querySelector('[data-stop="date"]')
        ?.classList.toggle("is-filled", hasDate);
      anchorForm
        .querySelector('[data-stop="post"]')
        ?.classList.toggle("is-filled", hasPost);

      updateShiftChip();
    }

    function showAnchorPanel() {
      schedulePanel.hidden = true;
      schedulePanel.classList.remove("is-visible");
      anchorPanel.hidden = false;
      dateInput.focus({ preventScroll: true });
      updateAnchorState();
    }

    function showSchedulePanel() {
      anchorPanel.hidden = true;
      schedulePanel.hidden = false;
      requestAnimationFrame(() => {
        schedulePanel.classList.add("is-visible");
      });
    }

    function setError(element, message) {
      if (!message) {
        element.hidden = true;
        element.textContent = "";
        return;
      }
      element.hidden = false;
      element.textContent = message;
    }

    function shiftClass(label) {
      switch (label) {
        case "24班":
          return "is-24";
        case "白班":
          return "is-day";
        case "夜班":
          return "is-night";
        default:
          return "is-rest";
      }
    }

    function monthDayLabel(day, label) {
      return `${previewMonth.textContent}${day}日，${label || "休息"}`;
    }

    function formatAnchorSummary(anchorDate, post) {
      const [, month, day] = anchorDate.split("-").map(Number);
      return `${month}月${day}日 · ${post}`;
    }

    function renderCalendar(data) {
      calendar.replaceChildren();

      for (let index = 0; index < data.firstWeekday; index += 1) {
        const placeholder = document.createElement("div");
        placeholder.className = "calendar-placeholder";
        placeholder.setAttribute("aria-hidden", "true");
        calendar.append(placeholder);
      }

      const now = new Date();
      const isCurrentMonth =
        now.getFullYear() === data.year && now.getMonth() + 1 === data.month;

      for (const item of data.days) {
        const cell = document.createElement("div");
        cell.className = `calendar-cell ${shiftClass(item.label)}`;
        if (isCurrentMonth && now.getDate() === item.day) {
          cell.classList.add("is-today");
        }
        cell.setAttribute("aria-label", monthDayLabel(item.day, item.label));

        const number = document.createElement("span");
        number.className = "day-number";
        number.textContent = String(item.day);

        const mark = document.createElement("span");
        mark.className = "shift-mark";
        mark.textContent = item.label || "休";

        cell.append(number, mark);
        calendar.append(cell);
      }

      calendarShell.setAttribute("aria-busy", "false");
    }

    function renderAnchorData(anchor, data) {
      currentAttendance = data;
      previewMonth.textContent = data.monthTitle;
      anchorSummary.textContent = formatAnchorSummary(anchor.anchorDate, anchor.post);
      exportDate.value = anchor.anchorDate;
      exportPost.value = anchor.post;
      renderCalendar(data);
      scheduleTitle.focus({ preventScroll: true });
      announce("本月班表已生成");
    }

    async function displayAnchor(anchor, preparedData) {
      setError(scheduleError, "");
      if (!preparedData) {
        calendarShell.setAttribute("aria-busy", "true");
      }
      showSchedulePanel();

      try {
        const data = preparedData || await preview(anchor);
        renderAnchorData(anchor, data);
      } catch (error) {
        calendarShell.setAttribute("aria-busy", "false");
        if (error.status === 401) {
          window.location.assign("/access?notice=session_ended");
          return;
        }
        if (error.status === 409) {
          removeAnchor(key);
          showAnchorPanel();
          setError(anchorError, "班表已更新，请重新定位");
          return;
        }
        setError(scheduleError, error.message);
        scheduleError.focus({ preventScroll: true });
      }
    }

    anchorForm.addEventListener("input", () => {
      setError(anchorError, "");
      updateAnchorState();
    });
    anchorForm.addEventListener("change", () => {
      setError(anchorError, "");
      updateAnchorState();
    });
    dateInput.addEventListener("change", () => {
      if (dateInput.value && !postSelect.value) {
        postSelect.focus({ preventScroll: true });
      }
    });
    anchorForm.addEventListener("submit", async (event) => {
      event.preventDefault();
      setError(anchorError, "");

      const anchor = {
        version: 1,
        revisionId,
        anchorDate: dateInput.value,
        phase: Number(postSelect.value),
        post: selectedPost(),
      };

      if (!anchor.anchorDate || !anchor.post) {
        setError(anchorError, "请选择上班日期和岗位");
        return;
      }

      submitButton.disabled = true;
      submitButton.classList.add("is-busy");
      submitButton.setAttribute("aria-busy", "true");
      const buttonLabel = submitButton.textContent;
      submitButton.textContent = "正在生成本月班表";
      try {
        const data = await preview(anchor);
        anchor.phase = data.phase;
        saveAnchor(key, anchor);
        vibrate();
        await displayAnchor(anchor, data);
      } catch (error) {
        if (error.status === 401) {
          window.location.assign("/access?notice=session_ended");
          return;
        }
        if (error.status === 409) {
          removeAnchor(key);
          setError(anchorError, "班表已更新，请重新定位");
          return;
        }
        setError(anchorError, error.message);
      } finally {
        submitButton.classList.remove("is-busy");
        submitButton.removeAttribute("aria-busy");
        submitButton.textContent = buttonLabel;
        updateAnchorState();
      }
    });

    reanchorButton.addEventListener("click", () => {
      removeAnchor(key);
      dateInput.value = "";
      postSelect.value = "";
      updateAnchorState();
      showAnchorPanel();
      announce("可以重新定位");
    });

    exportButton.addEventListener("pointerdown", () => {
      vibrate(5);
    });

    copyButton.addEventListener("pointerdown", () => {
      vibrate(5);
    });
    copyButton.addEventListener("click", async () => {
      if (!currentAttendance) return;

      const label = copyButton.textContent;
      copyButton.disabled = true;
      copyButton.textContent = "正在复制";
      try {
        await writeClipboard(currentAttendance.copyText || "");
        vibrate();
        copyButton.textContent = "已复制";
        announce("整行考勤已复制，可以粘贴到 Excel");
      } catch {
        copyButton.textContent = "复制失败";
        announce("无法访问剪贴板，请下载 Excel");
      }

      window.setTimeout(() => {
        copyButton.textContent = label;
        copyButton.disabled = false;
      }, 1400);
    });

    const stored = readStoredAnchor(key, revisionId);
    if (stored) {
      const option = Array.from(postSelect.options).find(
        (item) => item.dataset.post === stored.post,
      );
      if (option) {
        dateInput.value = stored.anchorDate;
        postSelect.value = option.value;
        updateAnchorState();
        displayAnchor(stored);
        return;
      }
      removeAnchor(key);
    }

    showAnchorPanel();
  }

  function initAdmin() {
    const generateButtons = document.querySelectorAll("[data-generate-code]");
    function generateAccessCode() {
      if (!window.crypto?.getRandomValues) return "";
      const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789";
      const random = new Uint8Array(8);
      window.crypto.getRandomValues(random);
      return Array.from(random, (value) => alphabet[value % alphabet.length]).join("");
    }

    generateButtons.forEach((button) => {
      button.addEventListener("click", () => {
        const input = document.getElementById(button.dataset.codeTarget);
        const code = generateAccessCode();
        if (!input || !code) {
          announce("当前浏览器无法生成访问码，请手动输入");
          return;
        }

        input.value = code;
        input.focus();
        input.select();
        announce("已生成新的访问码");
      });
    });

    const filterButtons = document.querySelectorAll("[data-cycle-filter]");
    const cycleItems = document.querySelectorAll("[data-cycle-state]");
    const manageButtons = document.querySelectorAll("[data-cycle-toggle]");

    function closeCyclePanels() {
      document.querySelectorAll(".cycle-item.is-managing").forEach((item) => {
        item.classList.remove("is-managing");
        const control = item.querySelector(".cycle-manage-panel");
        const trigger = item.querySelector("[data-cycle-toggle]");
        if (control) control.hidden = true;
        if (trigger) {
          trigger.textContent = "管理";
          trigger.setAttribute("aria-expanded", "false");
        }
      });
    }

    filterButtons.forEach((button) => {
      button.addEventListener("click", () => {
        const filter = button.dataset.cycleFilter;
        filterButtons.forEach((item) => {
          const selected = item === button;
          item.classList.toggle("is-active", selected);
          item.setAttribute("aria-pressed", String(selected));
        });
        cycleItems.forEach((item) => {
          item.hidden =
            filter !== "all" && item.dataset.cycleState !== filter;
        });
      });
    });

    manageButtons.forEach((button) => {
      button.addEventListener("click", () => {
        const item = button.closest(".cycle-item");
        const control = document.getElementById(button.getAttribute("aria-controls"));
        if (!item || !control) return;

        const willOpen = control.hidden;
        closeCyclePanels();
        if (willOpen) {
          control.hidden = false;
          item.classList.add("is-managing");
          button.textContent = "收起";
          button.setAttribute("aria-expanded", "true");
        }
      });
    });

    document.querySelectorAll("[data-confirm-delete]").forEach((form) => {
      form.addEventListener("submit", (event) => {
        const title = form.dataset.cycleTitle || "此周期";
        if (!window.confirm(`删除“${title}”后无法恢复，确定继续？`)) {
          event.preventDefault();
        }
      });
    });
  }

  if (page === "employee") initEmployee();
  if (page === "admin" || page === "admin-preview") initAdmin();
})();
