(() => {
  "use strict";

  const page = document.body.dataset.page;
  const csrf = document.querySelector('meta[name="csrf-token"]')?.content || "";
  const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const liveRegion = document.getElementById("live-region");
  const supportsWebAnimations = typeof Element.prototype.animate === "function";

  function animateIn(
    element,
    {
      distance = 12,
      scale = 0.992,
      blur = 6,
      duration = 440,
      delay = 0,
    } = {},
  ) {
    if (!element || !supportsWebAnimations) return;
    element.getAnimations().forEach((animation) => {
      if (animation.id === "ui-enter" || animation.id === "ui-close") {
        animation.cancel();
      }
    });

    if (reduceMotion) {
      const fade = element.animate(
        [{ opacity: 0 }, { opacity: 1 }],
        { duration: 160, delay, easing: "ease-out", fill: "backwards" },
      );
      fade.id = "ui-enter";
      return;
    }

    const animation = element.animate(
      [
        {
          opacity: 0,
          transform: `translate3d(0, ${distance}px, 0) scale(${scale})`,
          filter: `blur(${blur}px)`,
        },
        {
          opacity: 1,
          transform: "translate3d(0, 0, 0) scale(1)",
          filter: "blur(0px)",
        },
      ],
      {
        duration,
        delay,
        easing: "cubic-bezier(0.16, 1, 0.3, 1)",
        fill: "backwards",
      },
    );
    animation.id = "ui-enter";
  }

  function pulse(element) {
    if (!element || !supportsWebAnimations || reduceMotion) return;
    const animation = element.animate(
      [
        { transform: "scale(1)" },
        { transform: "scale(0.985)" },
        { transform: "scale(1)" },
      ],
      {
        duration: 280,
        easing: "cubic-bezier(0.22, 1, 0.36, 1)",
      },
    );
    animation.id = "ui-pulse";
  }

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

  const appConfirmDialog = document.getElementById("app-confirm-dialog");
  const appConfirmKicker = appConfirmDialog?.querySelector("[data-confirm-kicker]");
  const appConfirmTitle = appConfirmDialog?.querySelector("[data-confirm-title]");
  const appConfirmDescription = appConfirmDialog?.querySelector(
    "[data-confirm-description]",
  );
  const appConfirmCancel = appConfirmDialog?.querySelector("[data-confirm-cancel]");
  const appConfirmAccept = appConfirmDialog?.querySelector("[data-confirm-accept]");
  let appConfirmResolve = null;

  appConfirmCancel?.addEventListener("click", () => {
    appConfirmDialog?.close("cancel");
  });
  appConfirmAccept?.addEventListener("click", () => {
    appConfirmDialog?.close("confirm");
  });
  appConfirmDialog?.addEventListener("click", (event) => {
    if (event.target === appConfirmDialog) {
      appConfirmDialog.close("cancel");
    }
  });
  appConfirmDialog?.addEventListener("close", () => {
    const resolve = appConfirmResolve;
    appConfirmResolve = null;
    resolve?.(appConfirmDialog.returnValue === "confirm");
  });

  function showAppConfirm({
    title = "确认操作",
    description = "",
    kicker = "CONFIRM ACTION",
    confirmLabel = "确认",
    cancelLabel = "取消",
    tone = "default",
    focus = "cancel",
  } = {}) {
    if (
      !appConfirmDialog ||
      !appConfirmKicker ||
      !appConfirmTitle ||
      !appConfirmDescription ||
      !appConfirmAccept ||
      !appConfirmCancel ||
      typeof appConfirmDialog.showModal !== "function" ||
      appConfirmDialog.open
    ) {
      return Promise.resolve(false);
    }

    appConfirmDialog.dataset.tone = tone;
    appConfirmDialog.returnValue = "";
    appConfirmKicker.textContent = kicker;
    appConfirmTitle.textContent = title;
    appConfirmDescription.textContent = description;
    appConfirmCancel.textContent = cancelLabel;
    appConfirmAccept.textContent = confirmLabel;
    appConfirmAccept.classList.toggle("danger-button", tone === "danger");
    appConfirmAccept.classList.toggle("primary-button", tone !== "danger");

    return new Promise((resolve) => {
      appConfirmResolve = resolve;
      appConfirmDialog.showModal();
      const focusTarget = focus === "confirm" ? appConfirmAccept : appConfirmCancel;
      focusTarget.focus({ preventScroll: true });
    });
  }

  function confirmFormSubmission(event, options) {
    const form = event.currentTarget;
    if (!(form instanceof HTMLFormElement)) return;
    if (form.dataset.confirmBypass === "true") {
      delete form.dataset.confirmBypass;
      return;
    }

    event.preventDefault();
    const submitter =
      event.submitter instanceof HTMLElement ? event.submitter : null;
    showAppConfirm(options).then((confirmed) => {
      if (!confirmed || !form.isConnected) return;
      form.dataset.confirmBypass = "true";
      try {
        if (submitter) form.requestSubmit(submitter);
        else form.requestSubmit();
      } finally {
        delete form.dataset.confirmBypass;
      }
    });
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

  function readStoredAnchor(key, groupId) {
    try {
      const raw = window.localStorage.getItem(key);
      if (!raw) return null;
      const value = JSON.parse(raw);
      if (
        value?.version !== 1 ||
        Number(value.groupId) !== Number(groupId) ||
        !Number(value.revisionId) ||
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

  function initEmployeeLogoutChoice() {
    const app = document.getElementById("employee-app");
    const logoutForm = document.querySelector("[data-employee-logout]");
    const dialog = document.getElementById("logout-record-dialog");
    const rememberChoice = document.getElementById("logout-remember-choice");
    const cancelButton = document.getElementById("logout-cancel");
    const confirmButton = document.getElementById("logout-confirm");
    const choiceInputs = dialog?.querySelectorAll(
      'input[name="logout_record_choice"]',
    );
    const groupId = Number(app?.dataset.group);
    if (
      !logoutForm ||
      !dialog ||
      !rememberChoice ||
      !cancelButton ||
      !confirmButton ||
      !choiceInputs?.length ||
      typeof dialog.showModal !== "function" ||
      !Number.isFinite(groupId) ||
      groupId <= 0
    ) {
      return;
    }

    const preferenceKey = `dutyAttendanceLogoutPreferenceV1:${groupId}`;
    const anchorKey = `dutyAttendanceAnchorV2:${groupId}`;
    const editPrefix = `dutyAttendanceEditsV1:${groupId}:`;
    let lastLogoutTrigger = null;
    let submittingLogout = false;

    function selectedChoice() {
      return (
        dialog.querySelector('input[name="logout_record_choice"]:checked')
          ?.value || "keep"
      );
    }

    function readPreference() {
      try {
        const value = window.localStorage.getItem(preferenceKey);
        return value === "keep" || value === "clear" ? value : "";
      } catch {
        return "";
      }
    }

    function savePreference(choice) {
      try {
        if (rememberChoice.checked) {
          window.localStorage.setItem(preferenceKey, choice);
        } else {
          window.localStorage.removeItem(preferenceKey);
        }
      } catch {
        // The logout choice still applies to this session when storage is unavailable.
      }
    }

    function clearGroupRecords() {
      try {
        window.localStorage.removeItem(anchorKey);
        const editKeys = [];
        for (let index = 0; index < window.localStorage.length; index += 1) {
          const key = window.localStorage.key(index);
          if (key?.startsWith(editPrefix)) {
            editKeys.push(key);
          }
        }
        editKeys.forEach((key) => window.localStorage.removeItem(key));
      } catch {
        // Logout remains available if browser storage is inaccessible.
      }
    }

    function syncChoiceState() {
      const clear = selectedChoice() === "clear";
      confirmButton.textContent = clear ? "清除并退出" : "保留并退出";
      confirmButton.classList.toggle("danger-button", clear);
      confirmButton.classList.toggle("primary-button", !clear);
    }

    function openLogoutDialog(event) {
      event.preventDefault();
      if (submittingLogout) return;

      const preference = readPreference();
      const choice = preference || "keep";
      choiceInputs.forEach((input) => {
        input.checked = input.value === choice;
      });
      rememberChoice.checked = Boolean(preference);
      syncChoiceState();
      lastLogoutTrigger = event.submitter || document.activeElement;
      dialog.showModal();
      dialog
        .querySelector('input[name="logout_record_choice"]:checked')
        ?.focus({ preventScroll: true });
    }

    function closeLogoutDialog() {
      dialog.close("cancel");
    }

    function submitLogout() {
      if (submittingLogout) return;
      submittingLogout = true;
      const choice = selectedChoice();
      savePreference(choice);
      if (choice === "clear") {
        clearGroupRecords();
      }
      HTMLFormElement.prototype.submit.call(logoutForm);
    }

    logoutForm.addEventListener("submit", openLogoutDialog);
    cancelButton.addEventListener("click", closeLogoutDialog);
    confirmButton.addEventListener("click", submitLogout);
    choiceInputs.forEach((input) => {
      input.addEventListener("change", syncChoiceState);
    });
    dialog.addEventListener("close", () => {
      if (!submittingLogout && lastLogoutTrigger instanceof HTMLElement) {
        lastLogoutTrigger.focus();
      }
    });
    dialog.addEventListener("click", (event) => {
      if (event.target === dialog) {
        closeLogoutDialog();
      }
    });
  }

  async function preview(anchor) {
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 15000);
    try {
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
        signal: controller.signal,
      });

      const body = await response.json().catch(() => ({}));
      if (!response.ok) {
        const error = new Error(body.error || "班表暂时无法读取");
        error.status = response.status;
        throw error;
      }

      return body;
    } catch (error) {
      if (error.name === "AbortError") {
        throw new Error("网络响应超时，请稍后重试");
      }
      throw error;
    } finally {
      window.clearTimeout(timeout);
    }
  }

  function initEmployee() {
    const app = document.getElementById("employee-app");
    if (!app || app.dataset.hasSchedule !== "true") return;

    const groupId = Number(app.dataset.group);
    const key = `dutyAttendanceAnchorV2:${groupId}`;
    const revisionId = Number(app.dataset.revision);
    const monthTitle = app.dataset.monthTitle || "";
    const anchorPanel = document.getElementById("anchor-panel");
    const schedulePanel = document.getElementById("schedule-panel");
    const anchorForm = document.getElementById("anchor-form");
    const cycleSelect = document.getElementById("anchor-cycle");
    const dateInput = document.getElementById("anchor-date");
    const dateWheel = document.getElementById("anchor-date-wheel");
    const todayButton = document.getElementById("anchor-today");
    const postSelect = document.getElementById("anchor-post");
    const postWheel = document.getElementById("anchor-post-wheel");
    const postWheelShell = postWheel?.closest(".post-wheel-shell");
    const submitButton = document.getElementById("anchor-submit");
    const shiftChip = document.getElementById("anchor-shift");
    const anchorError = document.getElementById("anchor-error");
    const scheduleError = document.getElementById("schedule-error");
    const calendar = document.getElementById("calendar-grid");
    const calendarShell = document.getElementById("calendar-shell");
    const anchorSummary = document.getElementById("anchor-summary");
    const workHoursTotal = document.getElementById("work-hours-total");
    const workHoursDayCount = document.getElementById("work-hours-day-count");
    const workHoursNightCount = document.getElementById("work-hours-night-count");
    const workHours24Count = document.getElementById("work-hours-24-count");
    const copyIncludeHours = document.getElementById("copy-include-hours");
    const reanchorButton = document.getElementById("reanchor-button");
    const editScheduleButton = document.getElementById("edit-schedule-button");
    const cancelEditButton = document.getElementById("cancel-edit-button");
    const shiftPicker = document.getElementById("calendar-shift-picker");
    const shiftPickerTitle = document.getElementById("calendar-shift-picker-title");
    const shiftOptions = shiftPicker?.querySelectorAll("[data-edit-label]") || [];
    const exportForm = document.getElementById("export-form");
    const exportAnchorRevision = document.getElementById("export-anchor-revision");
    const exportDate = document.getElementById("export-anchor-date");
    const exportPhase = document.getElementById("export-phase");
    const exportEdits = document.getElementById("export-edits");
    const copyButton = document.getElementById("copy-button");
    const exportButton = document.getElementById("export-button");
    const scheduleTitle = document.getElementById("schedule-title");
    const cycleConflicts = document.getElementById("cycle-conflicts");
    const cycleConflictsTitle = document.getElementById("cycle-conflicts-title");
    const cycleConflictsSummary = document.getElementById("cycle-conflicts-summary");
    const cycleConflictsDetails = document.getElementById("cycle-conflicts-details");
    const cycleConflictList = document.getElementById("cycle-conflict-list");
    let currentAttendance = null;
    let currentEditStorageKey = "";
    let editSnapshot = null;
    let selectedEditDay = 0;
    let isEditingSchedule = false;

    if (
      !anchorPanel ||
      !schedulePanel ||
      !anchorForm ||
      !dateInput ||
      !dateWheel ||
      !todayButton ||
      !postSelect ||
      !postWheel ||
      !postWheelShell ||
      !submitButton ||
      !shiftChip ||
      !anchorError ||
      !scheduleError ||
      !calendar ||
      !calendarShell ||
      !anchorSummary ||
      !workHoursTotal ||
      !workHoursDayCount ||
      !workHoursNightCount ||
      !workHours24Count ||
      !copyIncludeHours ||
      !reanchorButton ||
      !editScheduleButton ||
      !cancelEditButton ||
      !shiftPicker ||
      !shiftPickerTitle ||
      !exportForm ||
      !exportAnchorRevision ||
      !exportDate ||
      !exportPhase ||
      !exportEdits ||
      !copyButton ||
      !exportButton ||
      !scheduleTitle ||
      !cycleConflicts ||
      !cycleConflictsTitle ||
      !cycleConflictsSummary ||
      !cycleConflictsDetails ||
      !cycleConflictList
    ) {
      return;
    }

    const copyHoursPreferenceKey = "dutyAttendanceCopyHoursV1";

    function readCopyHoursPreference() {
      try {
        return window.localStorage.getItem(copyHoursPreferenceKey) !== "false";
      } catch {
        return true;
      }
    }

    function saveCopyHoursPreference(includeHours) {
      try {
        window.localStorage.setItem(copyHoursPreferenceKey, String(includeHours));
      } catch {
        // The switch still applies to this session when storage is unavailable.
      }
    }

    copyIncludeHours.checked = readCopyHoursPreference();

    function selectedPost() {
      const option = postSelect.options[postSelect.selectedIndex];
      return option?.dataset.post || "";
    }

    function selectedLabel() {
      const option = postSelect.options[postSelect.selectedIndex];
      return option?.dataset.label || "";
    }

    function updateShiftChip() {
      const confirmed = postSelect.dataset.confirmed === "true";
      const label = selectedLabel();
      shiftChip.className = "shift-chip";
      if (!label || !confirmed) {
        shiftChip.textContent = "待确认";
        shiftChip.classList.add("is-visible", "is-pending");
        return;
      }

      shiftChip.textContent = label;
      shiftChip.classList.add("is-visible", shiftClass(label));
    }

    function updateAnchorState() {
      const hasDate = Boolean(dateInput.value);
      const hasPost = Boolean(
        postSelect.value &&
          selectedPost() &&
          postSelect.dataset.confirmed === "true",
      );
      submitButton.disabled = !(hasDate && hasPost);

      anchorForm
        .querySelector('[data-stop="date"]')
        ?.classList.toggle("is-filled", hasDate);
      anchorForm
        .querySelector('[data-stop="post"]')
        ?.classList.toggle("is-filled", hasPost);

      updateShiftChip();
    }

    function showAnchorPanel(shouldAnimate = true) {
      schedulePanel.hidden = true;
      anchorPanel.hidden = false;
      if (shouldAnimate) {
        animateIn(anchorPanel, { distance: 10, duration: 400 });
        window.scrollTo({
          top: 0,
          behavior: reduceMotion ? "auto" : "smooth",
        });
        dateWheel.focus({ preventScroll: true });
      }
      updateAnchorState();
    }

    function showSchedulePanel() {
      anchorPanel.hidden = true;
      schedulePanel.hidden = false;
      animateIn(schedulePanel, { distance: 18, duration: 520 });
      window.scrollTo({
        top: 0,
        behavior: reduceMotion ? "auto" : "smooth",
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
      animateIn(element, { distance: 6, scale: 1, duration: 260 });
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

    const civilDay = 24 * 60 * 60 * 1000;
    const wheelItemHeight = 42;
    const weekdayNames = [
      "周日",
      "周一",
      "周二",
      "周三",
      "周四",
      "周五",
      "周六",
    ];
    const relativeDates = new Map([
      [-2, "前天"],
      [-1, "昨天"],
      [0, "今天"],
      [1, "明天"],
      [2, "后天"],
    ]);

    function parseDateValue(value) {
      const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value || "");
      if (!match) return null;

      const year = Number(match[1]);
      const month = Number(match[2]);
      const day = Number(match[3]);
      const date = new Date(Date.UTC(year, month - 1, day));
      if (
        date.getUTCFullYear() !== year ||
        date.getUTCMonth() + 1 !== month ||
        date.getUTCDate() !== day
      ) {
        return null;
      }

      return date;
    }

    function formatDateValue(date) {
      const year = date.getUTCFullYear();
      const month = String(date.getUTCMonth() + 1).padStart(2, "0");
      const day = String(date.getUTCDate()).padStart(2, "0");
      return `${year}-${month}-${day}`;
    }

    function addDays(date, amount) {
      return new Date(date.getTime() + amount * civilDay);
    }

    function dateLabel(date, today) {
      const offset = Math.round((date.getTime() - today.getTime()) / civilDay);
      const relative =
        relativeDates.get(offset) || weekdayNames[date.getUTCDay()];
      const calendar = `${date.getUTCMonth() + 1}月${date.getUTCDate()}日 ${
        weekdayNames[date.getUTCDay()]
      }`;

      return {
        relative,
        calendar,
        accessible: `${relative}，${calendar}`,
      };
    }

    const todayDate =
      parseDateValue(dateWheel.dataset.today) ||
      parseDateValue(dateInput.value) ||
      new Date(Date.UTC(new Date().getFullYear(), new Date().getMonth(), 1));
    const monthStart = new Date(
      Date.UTC(todayDate.getUTCFullYear(), todayDate.getUTCMonth(), 1),
    );
    const monthEnd = new Date(
      Date.UTC(todayDate.getUTCFullYear(), todayDate.getUTCMonth() + 1, 0),
    );
    const monthDayCount = monthEnd.getUTCDate();
    let selectedDate = parseDateValue(dateInput.value) || todayDate;

    function isInCurrentMonth(date) {
      return (
        date &&
        date.getTime() >= monthStart.getTime() &&
        date.getTime() <= monthEnd.getTime()
      );
    }

    function clampToCurrentMonth(date) {
      if (date.getTime() < monthStart.getTime()) return monthStart;
      if (date.getTime() > monthEnd.getTime()) return monthEnd;
      return date;
    }

    function syncDateWheelSelection() {
      const value = formatDateValue(selectedDate);
      dateInput.value = value;
      let activeOption = null;

      dateWheel.querySelectorAll("[data-date]").forEach((option) => {
        const selected = option.dataset.date === value;
        option.classList.toggle("is-selected", selected);
        option.setAttribute("aria-selected", String(selected));
        if (selected) activeOption = option;
      });

      if (activeOption) {
        dateWheel.setAttribute("aria-activedescendant", activeOption.id);
      } else {
        dateWheel.removeAttribute("aria-activedescendant");
      }
      dateWheel.setAttribute(
        "aria-valuetext",
        dateLabel(selectedDate, todayDate).accessible,
      );
      updateAnchorState();
    }

    function renderDateWheel() {
      const fragment = document.createDocumentFragment();
      dateWheel.setAttribute(
        "aria-label",
        `${todayDate.getUTCFullYear()}年${todayDate.getUTCMonth() + 1}月上班日期`,
      );

      for (let index = 0; index < monthDayCount; index += 1) {
        const date = addDays(monthStart, index);
        const value = formatDateValue(date);
        const labels = dateLabel(date, todayDate);
        const option = document.createElement("div");
        const relative = document.createElement("span");
        const calendar = document.createElement("span");

        option.className = "date-wheel-option";
        option.id = `anchor-date-option-${value}`;
        option.dataset.date = value;
        option.setAttribute("role", "option");
        option.setAttribute("aria-selected", "false");

        relative.className = "date-wheel-relative";
        relative.textContent = labels.relative;
        calendar.className = "date-wheel-calendar";
        calendar.textContent = labels.calendar;
        option.append(relative, calendar);
        fragment.append(option);
      }

      dateWheel.replaceChildren(fragment);
      syncDateWheelSelection();
    }

    function scrollDateWheelToSelection(behavior = "auto") {
      const index = Math.round(
        (selectedDate.getTime() - monthStart.getTime()) / civilDay,
      );
      const top = index * wheelItemHeight;
      if (behavior === "smooth" && !reduceMotion) {
        dateWheel.scrollTo({ top, behavior: "smooth" });
      } else {
        dateWheel.scrollTop = top;
      }
    }

    function setWheelDate(date, behavior = "auto") {
      if (!(date instanceof Date) || Number.isNaN(date.getTime())) return;
      selectedDate = clampToCurrentMonth(date);
      syncDateWheelSelection();
      scrollDateWheelToSelection(behavior);
    }

    dateWheel.addEventListener("scroll", () => {
      const index = Math.max(
        0,
        Math.min(
          monthDayCount - 1,
          Math.round(dateWheel.scrollTop / wheelItemHeight),
        ),
      );
      const nextDate = addDays(monthStart, index);
      if (formatDateValue(nextDate) !== formatDateValue(selectedDate)) {
        selectedDate = nextDate;
        syncDateWheelSelection();
      }
    });
    dateWheel.addEventListener(
      "wheel",
      (event) => {
        const maxScroll =
          dateWheel.scrollHeight - dateWheel.clientHeight;
        const atStart = dateWheel.scrollTop <= 0 && event.deltaY < 0;
        const atEnd =
          dateWheel.scrollTop >= maxScroll - 1 && event.deltaY > 0;
        if (atStart || atEnd) event.preventDefault();
      },
      { passive: false },
    );

    dateWheel.addEventListener("click", (event) => {
      const option = event.target.closest("[data-date]");
      if (!option) return;

      const date = parseDateValue(option.dataset.date);
      if (date) setWheelDate(date, "smooth");
    });
    todayButton.addEventListener("click", () => {
      setWheelDate(todayDate, "smooth");
      dateWheel.focus({ preventScroll: true });
      announce("已回到今天");
    });
    dateWheel.addEventListener("keydown", (event) => {
      let amount = 0;
      switch (event.key) {
        case "ArrowUp":
          amount = -1;
          break;
        case "ArrowDown":
          amount = 1;
          break;
        case "PageUp":
          amount = -7;
          break;
        case "PageDown":
          amount = 7;
          break;
        case "Home":
          setWheelDate(todayDate);
          event.preventDefault();
          return;
        case "End":
          setWheelDate(monthEnd);
          event.preventDefault();
          return;
        default:
          return;
      }

      event.preventDefault();
      setWheelDate(addDays(selectedDate, amount));
    });

    if (!isInCurrentMonth(selectedDate)) selectedDate = todayDate;
    renderDateWheel();
    scrollDateWheelToSelection();
    cycleSelect?.addEventListener("change", () => {
      const selectedRevision = Number(cycleSelect.value);
      if (!selectedRevision) return;
      window.location.assign(`/app?cycle=${selectedRevision}`);
    });

    const postItems = Array.from(postSelect.options)
      .filter((option) => option.value && option.dataset.post)
      .map((option) => ({
        value: option.value,
        post: option.dataset.post,
        label: option.dataset.label || "",
      }));
    const postLoopCount = postItems.length <= 1 ? 1 : 9;
    const postCenterLoop = Math.floor(postLoopCount / 2);
    let selectedPostIndex = Math.max(
      0,
      postItems.findIndex((item) => item.value === postSelect.value),
    );
    let postConfirmed = false;
    let postWheelTimer = 0;
    let ignorePostScrollUntil = 0;
    let lastCenteredPostPosition = -1;

    function wrappedPostIndex(index) {
      return ((index % postItems.length) + postItems.length) % postItems.length;
    }

    function centeredPostPosition() {
      return Math.max(
        0,
        Math.min(
          postItems.length * postLoopCount - 1,
          Math.round(postWheel.scrollTop / wheelItemHeight),
        ),
      );
    }

    function syncPostWheelSelection() {
      if (postItems.length === 0) return;
      const selected = postItems[selectedPostIndex];
      const centeredPosition = centeredPostPosition();
      lastCenteredPostPosition = centeredPosition;
      let activeOption = null;
      postWheelShell.classList.toggle("is-unconfirmed", !postConfirmed);

      if (postConfirmed) {
        postSelect.value = selected.value;
        postSelect.dataset.confirmed = "true";
      } else {
        postSelect.value = "";
        postSelect.dataset.confirmed = "false";
      }

      postWheel.querySelectorAll("[data-post-index]").forEach((option) => {
        const position =
          Number(option.dataset.postCopy) * postItems.length +
          Number(option.dataset.postIndex);
        const isCentered = position === centeredPosition;
        const isSelected = postConfirmed && isCentered;
        option.classList.toggle("is-centered", isCentered);
        option.classList.toggle("is-selected", isSelected);
        option.setAttribute("aria-selected", String(isSelected));
        if (isCentered) activeOption = option;
      });

      if (activeOption) {
        postWheel.setAttribute("aria-activedescendant", activeOption.id);
      } else {
        postWheel.removeAttribute("aria-activedescendant");
      }
      postWheel.setAttribute(
        "aria-valuetext",
        postConfirmed
          ? `${selected.post}，${selected.label}`
          : "岗位尚未确认",
      );
      updateAnchorState();
    }

    function renderPostWheel() {
      if (postItems.length === 0) return;
      const fragment = document.createDocumentFragment();

      for (let copy = 0; copy < postLoopCount; copy += 1) {
        postItems.forEach((item, index) => {
          const option = document.createElement("div");
          const name = document.createElement("span");
          const shift = document.createElement("span");

          option.className = "post-wheel-option";
          option.id = `anchor-post-option-${copy}-${index}`;
          option.dataset.postIndex = String(index);
          option.dataset.postCopy = String(copy);
          option.setAttribute("role", "option");
          option.setAttribute("aria-selected", "false");

          name.className = "post-wheel-name";
          name.textContent = item.post;
          shift.className = `post-wheel-shift ${shiftClass(item.label)}`;
          shift.textContent = item.label;
          option.append(name, shift);
          fragment.append(option);
        });
      }

      postWheel.replaceChildren(fragment);
      syncPostWheelSelection();
    }

    function scrollPostWheelTo(index, behavior = "auto") {
      const target = (postCenterLoop * postItems.length + index) * wheelItemHeight;
      if (behavior === "smooth" && !reduceMotion) {
        postWheel.scrollTo({ top: target, behavior: "smooth" });
        return;
      }
      postWheel.scrollTop = target;
    }

    function setPostIndex(index, behavior = "auto", confirm = true) {
      if (postItems.length === 0) return;
      selectedPostIndex = wrappedPostIndex(index);
      if (confirm) postConfirmed = true;
      scrollPostWheelTo(selectedPostIndex, behavior);
      syncPostWheelSelection();
    }

    function settlePostWheel() {
      window.clearTimeout(postWheelTimer);
      postWheelTimer = window.setTimeout(() => {
        ignorePostScrollUntil = performance.now() + 50;
        const target =
          (postCenterLoop * postItems.length + selectedPostIndex) *
          wheelItemHeight;
        postWheel.scrollTop = target;
      }, 150);
    }

    postWheel.addEventListener("scroll", () => {
      if (
        postItems.length === 0 ||
        performance.now() < ignorePostScrollUntil
      ) {
        return;
      }

      const nextCenteredPosition = centeredPostPosition();
      const rawIndex = nextCenteredPosition;
      const nextIndex = wrappedPostIndex(rawIndex);
      if (
        !postConfirmed ||
        nextIndex !== selectedPostIndex ||
        nextCenteredPosition !== lastCenteredPostPosition
      ) {
        selectedPostIndex = nextIndex;
        postConfirmed = true;
        setError(anchorError, "");
        syncPostWheelSelection();
      }
      settlePostWheel();
    });
    postWheel.addEventListener("click", (event) => {
      const option = event.target.closest("[data-post-index]");
      if (!option) return;
      setPostIndex(Number(option.dataset.postIndex), "smooth");
    });
    postWheel.addEventListener("keydown", (event) => {
      let amount = 0;
      switch (event.key) {
        case "ArrowUp":
          amount = -1;
          break;
        case "ArrowDown":
          amount = 1;
          break;
        case "PageUp":
          amount = -5;
          break;
        case "PageDown":
          amount = 5;
          break;
        case "Home":
          setPostIndex(0);
          event.preventDefault();
          return;
        case "End":
          setPostIndex(postItems.length - 1);
          event.preventDefault();
          return;
        default:
          return;
      }

      event.preventDefault();
      setPostIndex(selectedPostIndex + amount);
    });

    function setPostWheelValue(value) {
      const index = postItems.findIndex((item) => item.value === value);
      if (index < 0) return false;
      setPostIndex(index);
      return true;
    }

    function resetPostWheel() {
      selectedPostIndex = 0;
      postConfirmed = false;
      if (postItems.length > 0) {
        ignorePostScrollUntil = performance.now() + 50;
        scrollPostWheelTo(0);
        syncPostWheelSelection();
      }
    }

    renderPostWheel();
    ignorePostScrollUntil = performance.now() + 50;
    scrollPostWheelTo(selectedPostIndex);
    syncPostWheelSelection();

    function normalizedEditLabel(value) {
      switch (value) {
        case "24班":
        case "白班":
        case "夜班":
          return value;
        case "":
        case "休息":
          return "";
        default:
          return null;
      }
    }

    function attendanceLabels(data = currentAttendance) {
      return data?.days?.map((day) => day.label || "") || [];
    }

    function workHoursSummary(data = currentAttendance) {
      let dayCount = 0;
      let nightCount = 0;
      let shift24Count = 0;

      for (const day of data?.days || []) {
        switch (day.label) {
          case "24班":
            shift24Count += 1;
            break;
          case "白班":
            dayCount += 1;
            break;
          case "夜班":
            nightCount += 1;
            break;
          default:
            break;
        }
      }

      return {
        dayCount,
        nightCount,
        shift24Count,
        totalHours: (dayCount + nightCount) * 12 + shift24Count * 24,
      };
    }

    function syncAttendanceCopy(data = currentAttendance) {
      if (!data) return;
      const labels = attendanceLabels(data);
      if (copyIncludeHours.checked) {
        labels.push(String(workHoursSummary(data).totalHours));
      }
      data.copyText = labels.join("\t");
    }

    function syncWorkHours(data = currentAttendance) {
      const summary = workHoursSummary(data);
      workHoursTotal.textContent = String(summary.totalHours);
      workHoursDayCount.textContent = String(summary.dayCount);
      workHoursNightCount.textContent = String(summary.nightCount);
      workHours24Count.textContent = String(summary.shift24Count);
    }

    function syncExportEdits(data = currentAttendance) {
      exportEdits.value = data ? JSON.stringify(attendanceLabels(data)) : "";
    }

    function editStorageKey(data, anchor) {
      if (!data?.year || !data?.month || !data?.phase && data?.phase !== 0) {
        return "";
      }
      return [
        "dutyAttendanceEditsV1",
        groupId,
        `${data.year}-${String(data.month).padStart(2, "0")}`,
        `phase-${data.phase}`,
        anchor.anchorDate,
      ].join(":");
    }

    function loadStoredEdits(data, anchor) {
      const storageKey = editStorageKey(data, anchor);
      if (!storageKey) return;
      currentEditStorageKey = storageKey;

      try {
        const raw = window.localStorage.getItem(storageKey);
        if (!raw) return;
        const labels = JSON.parse(raw);
        if (
          !Array.isArray(labels) ||
          labels.length !== data.days.length ||
          labels.some((label) => normalizedEditLabel(label) === null)
        ) {
          window.localStorage.removeItem(storageKey);
          return;
        }
        data.days.forEach((day, index) => {
          day.label = normalizedEditLabel(labels[index]);
        });
      } catch {
        // Invalid or inaccessible browser storage falls back to the calculated month.
      }
    }

    function saveCurrentEdits() {
      if (!currentEditStorageKey || !currentAttendance) return;
      try {
        window.localStorage.setItem(
          currentEditStorageKey,
          JSON.stringify(attendanceLabels()),
        );
      } catch {
        // Export still uses the edits for the current page session.
      }
    }

    function removeCurrentEdits() {
      if (!currentEditStorageKey) return;
      try {
        window.localStorage.removeItem(currentEditStorageKey);
      } catch {
        // Storage can be unavailable in private browsing modes.
      }
    }

    function monthDayLabel(day, label, post) {
      const shift = label || "休息";
      const postNote = post ? `，岗位备注${post}` : "";
      return `${monthTitle}${day}日，${shift}${postNote}`;
    }

    function formatAnchorSummary(anchorDate, post) {
      const [, month, day] = anchorDate.split("-").map(Number);
      return `${month}月${day}日 · ${post}`;
    }

    function appendCalendarRows(cells) {
      const rowCount = Math.ceil(cells.length / 7);
      for (let rowIndex = 0; rowIndex < rowCount; rowIndex += 1) {
        const row = document.createElement("div");
        row.className = "calendar-row";
        row.setAttribute("role", "row");
        for (let column = 0; column < 7; column += 1) {
          const cellIndex = rowIndex * 7 + column;
          const cell = cells[cellIndex] || document.createElement("div");
          if (!cells[cellIndex]) {
            cell.className = "calendar-placeholder";
            cell.style.setProperty("--cell-index", cellIndex);
            cell.setAttribute("aria-hidden", "true");
          }
          row.append(cell);
        }
        calendar.append(row);
      }
      calendar.setAttribute("aria-rowcount", String(rowCount));
      calendar.setAttribute("aria-colcount", "7");
    }

    function renderCalendarSkeleton() {
      calendar.replaceChildren();
      const placeholders = [];
      for (let index = 0; index < 35; index += 1) {
        const placeholder = document.createElement("div");
        placeholder.className = "calendar-placeholder";
        placeholder.style.setProperty("--cell-index", index);
        placeholder.setAttribute("aria-hidden", "true");
        placeholders.push(placeholder);
      }
      appendCalendarRows(placeholders);
    }

    function renderCalendar(data) {
      calendar.replaceChildren();
      const cells = [];

      for (let index = 0; index < data.firstWeekday; index += 1) {
        const placeholder = document.createElement("div");
        placeholder.className = "calendar-placeholder";
        placeholder.style.setProperty("--cell-index", index);
        placeholder.setAttribute("aria-hidden", "true");
        cells.push(placeholder);
      }

      const now = new Date();
      const isCurrentMonth =
        now.getFullYear() === data.year && now.getMonth() + 1 === data.month;

      for (const [index, item] of data.days.entries()) {
        const cell = document.createElement("div");
        cell.className = `calendar-cell ${shiftClass(item.label)}`;
        cell.style.setProperty("--cell-index", data.firstWeekday + index);
        cell.dataset.day = String(item.day);
        cell.setAttribute("role", "gridcell");
        cell.tabIndex = -1;
        if (isCurrentMonth && now.getDate() === item.day) {
          cell.classList.add("is-today");
        }
        cell.setAttribute(
          "aria-label",
          monthDayLabel(item.day, item.label, item.post),
        );

        const number = document.createElement("span");
        number.className = "day-number";
        number.textContent = String(item.day);

        const mark = document.createElement("span");
        mark.className = "shift-mark";
        mark.textContent = item.label || "休";

        const post = document.createElement("span");
        post.className = "shift-post-note";
        post.textContent = item.post || "";

        cell.append(number, mark, post);
        cells.push(cell);
      }

      appendCalendarRows(cells);
      calendarShell.setAttribute("aria-busy", "false");
    }

    function calendarCell(day) {
      return calendar.querySelector(`[data-day="${day}"]`);
    }

    function updateCalendarCell(day) {
      const cell = calendarCell(day.day);
      if (!cell) return;
      cell.classList.remove("is-24", "is-day", "is-night", "is-rest");
      cell.classList.add(shiftClass(day.label));
      cell.setAttribute(
        "aria-label",
        monthDayLabel(day.day, day.label, day.post) +
          (isEditingSchedule ? "，轻点编辑" : ""),
      );
      const mark = cell.querySelector(".shift-mark");
      if (mark) mark.textContent = day.label || "休";
      const post = cell.querySelector(".shift-post-note");
      if (post) post.textContent = day.post || "";
    }

    function setEditingCells(editing) {
      calendar.querySelectorAll(".calendar-cell").forEach((cell) => {
        cell.classList.toggle("is-editable", editing);
        cell.setAttribute("role", editing ? "button" : "gridcell");
        cell.tabIndex = editing ? 0 : -1;
        const day = Number(cell.dataset.day);
        const item = currentAttendance?.days?.find((entry) => entry.day === day);
        if (item) {
          cell.setAttribute(
            "aria-label",
            monthDayLabel(item.day, item.label, item.post) +
              (editing ? "，轻点编辑" : ""),
          );
        }
      });
    }

    function closeShiftPicker() {
      if (shiftPicker.hidden) return;
      const selectedCell = calendar.querySelector(
        ".calendar-cell.is-selected-for-edit",
      );
      selectedEditDay = 0;
      calendar
        .querySelectorAll(".calendar-cell.is-selected-for-edit")
        .forEach((cell) => cell.classList.remove("is-selected-for-edit"));

      if (!supportsWebAnimations || reduceMotion) {
        shiftPicker.hidden = true;
        return;
      }

      shiftPicker.getAnimations().forEach((animation) => {
        if (animation.id === "ui-enter") animation.cancel();
      });
      const closing = shiftPicker.animate(
        [
          { opacity: 1, transform: "translate3d(0, 0, 0) scale(1)", filter: "blur(0px)" },
          { opacity: 0, transform: "translate3d(0, 8px, 0) scale(0.985)", filter: "blur(5px)" },
        ],
        {
          duration: 150,
          easing: "cubic-bezier(0.4, 0, 1, 1)",
          fill: "forwards",
        },
      );
      closing.id = "ui-close";
      closing.onfinish = () => {
        shiftPicker.hidden = true;
        closing.cancel();
        selectedCell?.focus({ preventScroll: true });
      };
    }

    function syncShiftPickerOptions() {
      const item = currentAttendance?.days?.find(
        (day) => day.day === selectedEditDay,
      );
      if (!item) return;

      shiftPickerTitle.textContent = `${currentAttendance.month}月${item.day}日`;
      shiftOptions.forEach((option) => {
        const selected = normalizedEditLabel(option.dataset.editLabel) === item.label;
        option.classList.toggle("is-selected", selected);
        option.setAttribute("aria-pressed", String(selected));
      });
    }

    function openShiftPicker(day) {
      if (!isEditingSchedule || !currentAttendance) return;
      const item = currentAttendance.days.find((entry) => entry.day === day);
      if (!item) return;

      closeShiftPicker();
      selectedEditDay = day;
      const cell = calendarCell(day);
      cell?.classList.add("is-selected-for-edit");
      syncShiftPickerOptions();
      shiftPicker.hidden = false;
      animateIn(shiftPicker, {
        distance: 16,
        scale: 0.975,
        blur: 10,
        duration: 280,
      });
      shiftOptions[0]?.focus({ preventScroll: true });
      announce(`${currentAttendance.month}月${day}日，请选择班次`);
    }

    function setEditActionState(editing) {
      isEditingSchedule = editing;
      calendar.classList.toggle("is-editing", editing);
      editScheduleButton.classList.toggle("is-primary-action", editing);
      editScheduleButton.classList.toggle("is-completing", editing);
      editScheduleButton.setAttribute("aria-pressed", String(editing));
      editScheduleButton.textContent = editing ? "完成" : "编辑";
      cancelEditButton.hidden = !editing;
      reanchorButton.hidden = editing;
      copyButton.disabled = editing;
      exportButton.disabled = editing;
      setEditingCells(editing);
      if (!editing) closeShiftPicker();
    }

    function startEditing() {
      if (!currentAttendance || isEditingSchedule) return;
      editSnapshot = attendanceLabels();
      setEditActionState(true);
      pulse(editScheduleButton);
      vibrate();
      announce("编辑模式已开启，请选择要修改的日期");
    }

    function cancelEditing() {
      if (!currentAttendance || !isEditingSchedule) return;
      if (editSnapshot) {
        currentAttendance.days.forEach((day, index) => {
          day.label = editSnapshot[index] || "";
          updateCalendarCell(day);
        });
      }
      editSnapshot = null;
      syncAttendanceCopy();
      syncWorkHours();
      syncExportEdits();
      setEditActionState(false);
      editScheduleButton.focus({ preventScroll: true });
      announce("已取消本次修改");
    }

    function finishEditing() {
      if (!currentAttendance || !isEditingSchedule) return;
      editSnapshot = null;
      syncAttendanceCopy();
      syncWorkHours();
      syncExportEdits();
      saveCurrentEdits();
      setEditActionState(false);
      vibrate(12);
      pulse(editScheduleButton);
      announce("班表已更新，下载 Excel 或复制时会使用修改后的内容");
    }

    function chooseShift(label) {
      const normalized = normalizedEditLabel(label);
      const item = currentAttendance?.days?.find(
        (day) => day.day === selectedEditDay,
      );
      if (normalized === null || !item) return;

      item.label = normalized;
      updateCalendarCell(item);
      syncAttendanceCopy();
      syncWorkHours();
      syncExportEdits();
      const editedCell = calendarCell(item.day);
      closeShiftPicker();
      editedCell?.focus({ preventScroll: true });
      vibrate();
      pulse(editedCell);
      announce(`${currentAttendance.month}月${item.day}日已改为${normalized || "休息"}`);
    }

    function renderAnchorData(anchor, data) {
      currentAttendance = data;
      loadStoredEdits(data, anchor);
      syncAttendanceCopy(data);
      syncWorkHours(data);
      renderConflicts(data);
      const summary = formatAnchorSummary(anchor.anchorDate, anchor.post);
      anchorSummary.textContent = summary;
      anchorSummary.title = summary;
      exportAnchorRevision.value = String(anchor.revisionId);
      exportDate.value = anchor.anchorDate;
      exportPhase.value = String(data.phase);
      renderCalendar(data);
      syncExportEdits(data);
      setEditActionState(false);
      scheduleTitle.focus({ preventScroll: true });
      announce("本月班表已生成");
    }

    function renderConflicts(data) {
      const conflicts = Array.isArray(data.conflicts) ? data.conflicts : [];
      cycleConflictList.replaceChildren();
      if (conflicts.length === 0) {
        cycleConflicts.hidden = true;
        return;
      }

      const primary = (data.cycles || []).find((cycle) => cycle.isPrimary);
      const primaryTitle = primary?.title || "主周期";
      cycleConflictsTitle.textContent = `检测到 ${conflicts.length} 天存在周期冲突`;
      cycleConflictsSummary.textContent = `Excel 已按主周期「${primaryTitle}」导出，其他周期仅参与差异提示。`;
      cycleConflicts.hidden = false;

      for (const conflict of conflicts) {
        const item = document.createElement("li");
        const heading = document.createElement("strong");
        heading.textContent = `${data.month}月${conflict.day}日`;
        item.append(heading);

        const values = document.createElement("span");
        values.textContent = conflict.values
          .map(
            (value) =>
              `${value.title}${value.isPrimary ? "（主）" : ""}：${value.label || "休息"}`,
          )
          .join(" · ");
        item.append(values);
        cycleConflictList.append(item);
      }
      animateIn(cycleConflicts, { distance: 8, scale: 1, duration: 320 });
    }

    async function displayAnchor(anchor, preparedData) {
      setError(scheduleError, "");
      if (!preparedData) {
        calendarShell.setAttribute("aria-busy", "true");
        renderCalendarSkeleton();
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
        groupId,
        revisionId,
        anchorDate: dateInput.value,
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

    editScheduleButton.addEventListener("click", () => {
      if (isEditingSchedule) {
        finishEditing();
        return;
      }
      startEditing();
    });
    cancelEditButton.addEventListener("click", cancelEditing);

    calendar.addEventListener("click", (event) => {
      const cell = event.target.closest(".calendar-cell[data-day]");
      if (!cell) return;
      openShiftPicker(Number(cell.dataset.day));
    });
    calendar.addEventListener("keydown", (event) => {
      if (!isEditingSchedule) return;
      const cell = event.target.closest(".calendar-cell[data-day]");
      if (!cell || (event.key !== "Enter" && event.key !== " ")) return;
      event.preventDefault();
      openShiftPicker(Number(cell.dataset.day));
    });
    shiftOptions.forEach((option) => {
      option.addEventListener("click", () => {
        chooseShift(option.dataset.editLabel || "");
      });
    });
    shiftPicker.addEventListener("keydown", (event) => {
      if (event.key !== "Escape") return;
      event.preventDefault();
      closeShiftPicker();
      editScheduleButton.focus({ preventScroll: true });
    });
    document.addEventListener("pointerdown", (event) => {
      if (
        shiftPicker.hidden ||
        shiftPicker.contains(event.target) ||
        event.target.closest?.(".calendar-cell[data-day]")
      ) {
        return;
      }
      closeShiftPicker();
    });

    reanchorButton.addEventListener("click", () => {
      removeCurrentEdits();
      removeAnchor(key);
      showAnchorPanel();
      setWheelDate(todayDate);
      resetPostWheel();
      announce("可以重新定位");
    });

    exportButton.addEventListener("pointerdown", () => {
      vibrate(5);
    });

    copyButton.addEventListener("pointerdown", () => {
      vibrate(5);
    });
    copyIncludeHours.addEventListener("change", () => {
      saveCopyHoursPreference(copyIncludeHours.checked);
      syncAttendanceCopy();
      vibrate(5);
      announce(
        copyIncludeHours.checked
          ? "复制整行考勤时将追加本月工时"
          : "复制整行考勤时不再追加工时",
      );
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
        pulse(copyButton);
        announce(
          copyIncludeHours.checked
            ? "整行考勤和本月工时已复制，可以粘贴到 Excel"
            : "整行考勤已复制，可以粘贴到 Excel",
        );
      } catch {
        copyButton.textContent = "复制失败";
        announce("无法访问剪贴板，请下载 Excel");
      }

      window.setTimeout(() => {
        copyButton.textContent = label;
        copyButton.disabled = false;
      }, 1400);
    });

    const stored = readStoredAnchor(key, groupId);
    if (stored) {
      const storedDate = parseDateValue(stored.anchorDate);
      if (isInCurrentMonth(storedDate)) {
        if (Number(stored.revisionId) === revisionId) {
          const option = Array.from(postSelect.options).find(
            (item) => item.dataset.post === stored.post,
          );
          if (option) {
            setWheelDate(storedDate);
            setPostWheelValue(option.value);
          }
        }
        displayAnchor(stored);
        return;
      }
      removeAnchor(key);
    }

    showAnchorPanel(false);
  }

  function initTimelineCalendars() {
    const root = document.querySelector(".timeline-cycle-list");
    if (!root) return;

    const dayMilliseconds = 24 * 60 * 60 * 1000;
    const cursors = new WeakMap();
    let draggingGrid = null;
    let dragAnchor = null;

    function parseDate(value) {
      const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value || "");
      if (!match) return null;
      const date = new Date(
        Date.UTC(Number(match[1]), Number(match[2]) - 1, Number(match[3])),
      );
      if (
        date.getUTCFullYear() !== Number(match[1]) ||
        date.getUTCMonth() + 1 !== Number(match[2]) ||
        date.getUTCDate() !== Number(match[3])
      ) {
        return null;
      }
      return date;
    }

    function formatDate(value) {
      return [
        String(value.getUTCFullYear()).padStart(4, "0"),
        String(value.getUTCMonth() + 1).padStart(2, "0"),
        String(value.getUTCDate()).padStart(2, "0"),
      ].join("-");
    }

    function startOfMonth(value) {
      return new Date(Date.UTC(value.getUTCFullYear(), value.getUTCMonth(), 1));
    }

    function addMonths(value, amount) {
      return new Date(
        Date.UTC(value.getUTCFullYear(), value.getUTCMonth() + amount, 1),
      );
    }

    function daysInMonth(value) {
      return new Date(
        Date.UTC(value.getUTCFullYear(), value.getUTCMonth() + 1, 0),
      ).getUTCDate();
    }

    function addDays(value, amount) {
      return new Date(value.getTime() + amount * dayMilliseconds);
    }

    function controlsFor(calendar) {
      const startInput = document.getElementById(calendar.dataset.startInput);
      const endInput = document.getElementById(calendar.dataset.endInput);
      const grid = calendar.querySelector("[data-calendar-grid]");
      const monthLabel = calendar.querySelector("[data-calendar-month]");
      const previousButton = calendar.querySelector("[data-calendar-prev]");
      const nextButton = calendar.querySelector("[data-calendar-next]");
      if (!startInput || !endInput || !grid || !monthLabel) return null;
      return {
        calendar,
        startInput,
        endInput,
        grid,
        monthLabel,
        previousButton,
        nextButton,
      };
    }

    function selectedRange(controls) {
      const start = parseDate(controls.startInput.value);
      const end = parseDate(controls.endInput.value);
      if (!start || !end) return null;
      return start <= end ? { start, end } : { start: end, end: start };
    }

    function cursorFor(controls) {
      let cursor = cursors.get(controls.calendar);
      if (cursor) return cursor;
      const initialDate =
        parseDate(controls.startInput.value) ||
        parseDate(controls.endInput.value) ||
        new Date();
      cursor = startOfMonth(initialDate);
      cursors.set(controls.calendar, cursor);
      return cursor;
    }

    function renderCalendar(target) {
      const controls = controlsFor(target);
      if (!controls) return;

      const cursor = cursorFor(controls);
      const range = selectedRange(controls);
      const firstWeekday = cursor.getUTCDay();
      const totalDays = daysInMonth(cursor);
      const fragment = document.createDocumentFragment();

      controls.monthLabel.textContent = `${cursor.getUTCFullYear()}年${cursor.getUTCMonth() + 1}月`;
      for (let index = 0; index < firstWeekday; index += 1) {
        const placeholder = document.createElement("span");
        placeholder.className = "timeline-calendar-placeholder";
        fragment.append(placeholder);
      }

      for (let day = 1; day <= totalDays; day += 1) {
        const value = new Date(
          Date.UTC(cursor.getUTCFullYear(), cursor.getUTCMonth(), day),
        );
        const button = document.createElement("button");
        button.type = "button";
        button.className = "timeline-calendar-day";
        button.dataset.date = formatDate(value);
        button.textContent = String(day);
        button.setAttribute(
          "aria-label",
          `${cursor.getUTCFullYear()}年${cursor.getUTCMonth() + 1}月${day}日`,
        );
        if (
          range &&
          value.getTime() >= range.start.getTime() &&
          value.getTime() <= range.end.getTime()
        ) {
          button.classList.add("is-range");
        }
        if (range && value.getTime() === range.start.getTime()) {
          button.classList.add("is-start");
        }
        if (range && value.getTime() === range.end.getTime()) {
          button.classList.add("is-end");
        }
        button.setAttribute(
          "aria-pressed",
          String(button.classList.contains("is-range")),
        );
        fragment.append(button);
      }
      controls.grid.replaceChildren(fragment);
    }

    function currentControls() {
      return Array.from(
        root.querySelectorAll("[data-timeline-calendar]"),
        (calendar) => controlsFor(calendar),
      ).filter(Boolean);
    }

    function renderAll() {
      currentControls().forEach((controls) => renderCalendar(controls.calendar));
    }

    function setAdjacentRange(index, first, second) {
      if (!(first instanceof Date) || !(second instanceof Date)) return;
      const controls = currentControls();
      if (!controls[index]) return;

      let start = first <= second ? first : second;
      let end = first <= second ? second : first;
      let lowerBound = Number.NEGATIVE_INFINITY;
      let upperBound = Number.POSITIVE_INFINITY;

      if (index > 0) {
        const previousStart = parseDate(controls[index - 1].startInput.value);
        if (previousStart) {
          lowerBound = addDays(previousStart, 1).getTime();
        }
      }
      if (index < controls.length - 1) {
        const nextEnd = parseDate(controls[index + 1].endInput.value);
        if (nextEnd) {
          upperBound = addDays(nextEnd, -1).getTime();
        }
      }
      if (lowerBound > upperBound) return;

      start = new Date(
        Math.min(Math.max(start.getTime(), lowerBound), upperBound),
      );
      end = new Date(
        Math.min(Math.max(end.getTime(), start.getTime()), upperBound),
      );

      controls[index].startInput.value = formatDate(start);
      controls[index].endInput.value = formatDate(end);
      if (index > 0) {
        controls[index - 1].endInput.value = formatDate(addDays(start, -1));
      }
      if (index < controls.length - 1) {
        controls[index + 1].startInput.value = formatDate(addDays(end, 1));
      }
      renderAll();
    }

    function calendarIndex(calendar) {
      return currentControls().findIndex(
        (controls) => controls.calendar === calendar,
      );
    }

    root.addEventListener("pointerdown", (event) => {
      const grid = event.target.closest("[data-calendar-grid]");
      const day = event.target.closest("[data-date]");
      if (!grid || !day || !grid.contains(day)) return;

      event.preventDefault();
      draggingGrid = grid;
      dragAnchor = parseDate(day.dataset.date);
      grid.setPointerCapture?.(event.pointerId);
      const calendar = grid.closest("[data-timeline-calendar]");
      const index = calendarIndex(calendar);
      if (dragAnchor && index >= 0) {
        setAdjacentRange(index, dragAnchor, dragAnchor);
      }
    });

    root.addEventListener("pointermove", (event) => {
      if (!draggingGrid || !dragAnchor) return;
      const target = document.elementFromPoint(event.clientX, event.clientY);
      const day = target?.closest?.("[data-date]");
      if (!day || !draggingGrid.contains(day)) return;

      const current = parseDate(day.dataset.date);
      const calendar = draggingGrid.closest("[data-timeline-calendar]");
      const index = calendarIndex(calendar);
      if (current && index >= 0) {
        setAdjacentRange(index, dragAnchor, current);
      }
    });

    function finishSelection() {
      draggingGrid = null;
      dragAnchor = null;
    }
    root.addEventListener("pointerup", finishSelection);
    root.addEventListener("pointercancel", finishSelection);

    root.addEventListener("click", (event) => {
      const navigation = event.target.closest(
        "[data-calendar-prev], [data-calendar-next]",
      );
      if (navigation) {
        const calendar = navigation.closest("[data-timeline-calendar]");
        const controls = calendar ? controlsFor(calendar) : null;
        if (!controls) return;
        const amount = navigation.matches("[data-calendar-prev]") ? -1 : 1;
        cursors.set(calendar, addMonths(cursorFor(controls), amount));
        renderCalendar(calendar);
      }
    });

    root.addEventListener("change", (event) => {
      const input = event.target;
      const calendar = input.closest("[data-timeline-calendar]");
      if (!calendar) return;
      const index = calendarIndex(calendar);
      const controls = controlsFor(calendar);
      if (index < 0 || !controls) return;

      if (input.matches("[data-timeline-start]")) {
        const value = parseDate(input.value);
        if (!value) {
          renderAll();
          return;
        }
        cursors.set(calendar, startOfMonth(value));
        setAdjacentRange(index, value, parseDate(controls.endInput.value) || value);
      } else if (input.matches("[data-timeline-end]")) {
        const value = parseDate(input.value);
        if (!value) {
          renderAll();
          return;
        }
        setAdjacentRange(index, parseDate(controls.startInput.value) || value, value);
      }
    });

    root.addEventListener("timeline-layout-change", renderAll);
    renderAll();
  }

  function initAdmin() {
    const adminStage = document.querySelector("[data-admin-stage]");
    const adminTabs = Array.from(document.querySelectorAll("[data-admin-tab]"));
    const adminPanels = Array.from(document.querySelectorAll("[data-admin-panel]"));
    if (adminStage && adminTabs.length && adminPanels.length) {
      const panelNames = new Set(
        adminTabs.map((tab) => tab.dataset.adminTab),
      );
      let currentPanel = "";

      function activateAdminPanel(name, { updateLocation = true } = {}) {
        if (!panelNames.has(name)) return;
        const changed = currentPanel !== "" && currentPanel !== name;
        currentPanel = name;
        adminStage.dataset.activePanel = name;

        adminTabs.forEach((tab) => {
          const selected = tab.dataset.adminTab === name;
          tab.classList.toggle("is-active", selected);
          tab.setAttribute("aria-selected", String(selected));
          tab.tabIndex = selected ? 0 : -1;
        });
        adminPanels.forEach((panel) => {
          const selected = panel.dataset.adminPanel === name;
          panel.hidden = !selected;
          panel.classList.toggle("is-active", selected);
          if (selected && changed) {
            animateIn(panel, { distance: 10, blur: 4, duration: 360 });
          }
        });

        if (changed) {
          const selectedPanel = adminPanels.find(
            (panel) => panel.dataset.adminPanel === name,
          );
          window.requestAnimationFrame(() => {
            const tabBar = document.querySelector(".admin-tabs");
            if (!selectedPanel || !tabBar) return;
            const tabBarBottom = tabBar.getBoundingClientRect().bottom;
            const panelTop = selectedPanel.getBoundingClientRect().top;
            const revealOffset = 14;
            if (panelTop >= tabBarBottom + revealOffset) return;
            window.scrollBy({
              top: panelTop - tabBarBottom - revealOffset,
              behavior: reduceMotion ? "auto" : "smooth",
            });
          });
        }

        if (updateLocation) {
          const url = new URL(window.location.href);
          url.searchParams.set("panel", name);
          url.hash = `admin-panel-${name}`;
          window.history.replaceState(null, "", url);
        }
      }

      adminTabs.forEach((tab, index) => {
        tab.addEventListener("click", (event) => {
          event.preventDefault();
          activateAdminPanel(tab.dataset.adminTab);
          tab.focus({ preventScroll: true });
        });
        tab.addEventListener("keydown", (event) => {
          let nextIndex = index;
          if (event.key === "ArrowRight") nextIndex = (index + 1) % adminTabs.length;
          else if (event.key === "ArrowLeft") {
            nextIndex = (index - 1 + adminTabs.length) % adminTabs.length;
          } else if (event.key === "Home") nextIndex = 0;
          else if (event.key === "End") nextIndex = adminTabs.length - 1;
          else return;

          event.preventDefault();
          const nextTab = adminTabs[nextIndex];
          activateAdminPanel(nextTab.dataset.adminTab);
          nextTab.focus();
        });
      });

      const requestedPanel = adminStage.dataset.activePanel || "operations";
      activateAdminPanel(
        panelNames.has(requestedPanel) ? requestedPanel : "operations",
        { updateLocation: false },
      );
    }

    initTimelineCalendars();
    const generateButtons = document.querySelectorAll("[data-generate-code]");
    const focusPostLink = document.querySelector("[data-focus-post]");
    const mcpForm = document.querySelector("[data-mcp-settings]");
    const mcpRisk = mcpForm?.querySelector("[data-mcp-risk]");
    const tokenManager = mcpForm?.querySelector("[data-token-manager]");
    const tokenDialog = mcpForm?.querySelector("#mcp-token-dialog");

    if (tokenManager && tokenDialog && typeof tokenDialog.showModal === "function") {
      tokenManager.addEventListener("click", () => {
        tokenDialog.showModal();
        tokenDialog
          .querySelector("[data-dialog-close]")
          ?.focus({ preventScroll: true });
      });
      tokenDialog.querySelectorAll("[data-dialog-close]").forEach((button) => {
        button.addEventListener("click", () => tokenDialog.close("cancel"));
      });
      tokenDialog.addEventListener("click", (event) => {
        if (event.target === tokenDialog) {
          tokenDialog.close("cancel");
        }
      });
    }

    document.querySelectorAll("[data-copy-text-target]").forEach((button) => {
      button.addEventListener("click", async () => {
        const target = document.getElementById(button.dataset.copyTextTarget);
        if (!target) return;
        try {
          await writeClipboard(target.textContent.trim());
          announce("MCP token 已复制");
          pulse(button);
        } catch {
          announce("无法自动复制，请手动选择 token");
          window.getSelection()?.selectAllChildren(target);
        }
      });
    });

    if (mcpForm && mcpRisk) {
      const fullTier = mcpForm.querySelector(
        'input[name="permission_tier"][value="full"]',
      );
      const backupConfirm = mcpForm.querySelector(
        'input[name="backup_confirmed"]',
      );

      function syncMCPRisk() {
        const isFull = Boolean(fullTier?.checked);
        mcpRisk.classList.toggle("is-active", isFull);
        if (backupConfirm) {
          backupConfirm.disabled = !isFull;
          if (!isFull) backupConfirm.checked = false;
        }
      }

      mcpForm
        .querySelectorAll('input[name="permission_tier"]')
        .forEach((input) => input.addEventListener("change", syncMCPRisk));
      mcpForm.addEventListener("submit", (event) => {
        if (event.submitter?.matches("[data-backup-download]")) return;
        if (!fullTier?.checked) return;
        confirmFormSubmission(event, {
          title: "启用完全权限？",
          description:
            "完全权限允许 Agent 修改全部管理配置，并可停用或删除周期。请确认已经完成数据备份。",
          kicker: "MCP / PERMISSION",
          confirmLabel: "确认并保存",
          tone: "warning",
          focus: "confirm",
        });
      });
      syncMCPRisk();
    }

    const restoreForm = document.querySelector("[data-restore-form]");
    const backupFile = restoreForm?.querySelector("[data-backup-file]");
    const backupFileName = restoreForm?.querySelector("[data-backup-file-name]");
    backupFile?.addEventListener("change", () => {
      const file = backupFile.files?.[0];
      if (backupFileName) {
        backupFileName.textContent = file?.name || "选择 .db 文件";
      }
    });
    restoreForm?.addEventListener("submit", (event) => {
      confirmFormSubmission(event, {
        title: "恢复数据库？",
        description:
          "恢复会用备份替换当前全部数据，并退出当前管理员登录。系统会先自动保留当前数据的安全快照。",
        kicker: "DATA / RECOVERY",
        confirmLabel: "恢复数据",
        tone: "danger",
      });
    });

    focusPostLink?.addEventListener("click", (event) => {
      const input = document.getElementById(`post-${focusPostLink.dataset.focusPost}`);
      if (!input) return;

      event.preventDefault();
      input.scrollIntoView({
        behavior: reduceMotion ? "auto" : "smooth",
        block: "center",
      });
      window.setTimeout(
        () => input.focus({ preventScroll: true }),
        reduceMotion ? 0 : 280,
      );
    });

    function renumberTimelineCycles() {
      const form = document.querySelector(".timeline-publish-form");
      const cards = Array.from(
        document.querySelectorAll("[data-timeline-cycle]"),
      );
      if (!form) return cards;

      cards.forEach((card, newIndex) => {
        card.dataset.cycleIndex = String(newIndex);
        const label = card.querySelector("[data-cycle-label]");
        if (label) label.textContent = `周期 ${newIndex + 1}`;

        card.querySelectorAll("[name]").forEach((field) => {
          field.name = field.name
            .replace(
              /^(revision|share_token)_\d+$/,
              (_, prefix) => `${prefix}_${newIndex}`,
            )
            .replace(
              /^(export|post)_\d+_(\d+)$/,
              (_, prefix, entryIndex) =>
                `${prefix}_${newIndex}_${entryIndex}`,
            );
          if (field.name === "primary_sequence") {
            field.value = String(newIndex);
          }
        });

        card.querySelectorAll("[id]").forEach((field) => {
          field.id = field.id
            .replace(
              /^post-\d+-(\d+)$/,
              (_, entryIndex) => `post-${newIndex}-${entryIndex}`,
            );
        });
        card.querySelectorAll("label[for]").forEach((label) => {
          label.htmlFor = label.htmlFor
            .replace(
              /^post-\d+-(\d+)$/,
              (_, entryIndex) => `post-${newIndex}-${entryIndex}`,
            );
        });
      });

      const cycleCount = form.querySelector('input[name="cycle_count"]');
      if (cycleCount) cycleCount.value = String(cards.length);
      const cycleCountLabel = document.querySelector(
        "[data-timeline-cycle-count]",
      );
      if (cycleCountLabel) {
        cycleCountLabel.textContent =
          `${cards.length} 个周期 · 同一自然日并行计算`;
      }
      return cards;
    }

    document.querySelectorAll("[data-remove-pending-cycle]").forEach((button) => {
      button.addEventListener("click", () => {
        const cards = Array.from(
          document.querySelectorAll("[data-timeline-cycle]"),
        );
        if (cards.length <= 1) {
          announce("周期组至少需要保留一个周期");
          return;
        }

        const card = button.closest("[data-timeline-cycle]");
        if (!card) return;
        const primaryWasChecked =
          card.querySelector('input[name="primary_sequence"]')?.checked;
        card.remove();
        const remainingCards = renumberTimelineCycles();
        if (primaryWasChecked && remainingCards[0]) {
          const primary = remainingCards[0].querySelector(
            'input[name="primary_sequence"]',
          );
          if (primary) primary.checked = true;
        }
        announce("待发布周期已移除");
      });
    });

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
    const cycleList = document.querySelector(".cycle-list");
    const cycleItems = Array.from(
      document.querySelectorAll("[data-cycle-state]"),
    );
    const manageButtons = document.querySelectorAll("[data-cycle-toggle]");
    const emptyFilter = document.querySelector("[data-cycle-empty]");
    const cycleSearch = document.getElementById("cycle-search");
    const cycleSort = document.getElementById("cycle-sort");
    const visibleCountLabel = document.querySelector(
      "[data-cycle-visible-count]",
    );
    let currentCycleFilter = "all";
    let currentCycleQuery = "";
    let currentCycleSort = "newest";

    function setCyclePanelState(item, control, trigger, open) {
      control.getAnimations().forEach((animation) => {
        if (animation.id === "cycle-disclosure") animation.cancel();
      });

      if (open) {
        control.hidden = false;
        item.classList.add("is-managing");
        trigger.textContent = "收起";
        trigger.setAttribute("aria-expanded", "true");
        if (!supportsWebAnimations || reduceMotion) return;

        const height = control.scrollHeight;
        const animation = control.animate(
          [
            { height: "0px", opacity: 0, transform: "translate3d(0, -6px, 0)" },
            {
              height: `${height}px`,
              opacity: 1,
              transform: "translate3d(0, 0, 0)",
            },
          ],
          {
            duration: 360,
            easing: "cubic-bezier(0.22, 1, 0.36, 1)",
          },
        );
        animation.id = "cycle-disclosure";
        return;
      }

      item.classList.remove("is-managing");
      trigger.textContent = "管理";
      trigger.setAttribute("aria-expanded", "false");
      if (control.hidden) return;
      if (!supportsWebAnimations || reduceMotion) {
        control.hidden = true;
        return;
      }

      const startHeight = control.getBoundingClientRect().height;
      const animation = control.animate(
        [
          {
            height: `${startHeight}px`,
            opacity: 1,
            transform: "translate3d(0, 0, 0)",
          },
          {
            height: "0px",
            opacity: 0,
            transform: "translate3d(0, -4px, 0)",
          },
        ],
        {
          duration: 240,
          easing: "cubic-bezier(0.4, 0, 1, 1)",
          fill: "forwards",
        },
      );
      animation.id = "cycle-disclosure";
      animation.onfinish = () => {
        control.hidden = true;
        animation.cancel();
      };
    }

    function closeCyclePanels(except = null) {
      document.querySelectorAll(".cycle-item.is-managing").forEach((item) => {
        if (item === except) return;
        const control = item.querySelector(".cycle-manage-panel");
        const trigger = item.querySelector("[data-cycle-toggle]");
        if (control && trigger) {
          setCyclePanelState(item, control, trigger, false);
        }
      });
    }

    function cycleItemMatches(item) {
      const stateMatches =
        currentCycleFilter === "all" ||
        item.dataset.cycleState === currentCycleFilter;
      const queryMatches =
        !currentCycleQuery ||
        (item.dataset.cycleSearch || "")
          .toLocaleLowerCase("zh-CN")
          .includes(currentCycleQuery);
      return stateMatches && queryMatches;
    }

    function compareCycleItems(first, second) {
      switch (currentCycleSort) {
        case "name":
          return (first.dataset.cycleSearch || "").localeCompare(
            second.dataset.cycleSearch || "",
            "zh-CN",
          );
        case "uses": {
          const difference =
            Number(second.dataset.cycleUses || 0) -
            Number(first.dataset.cycleUses || 0);
          if (difference !== 0) return difference;
          break;
        }
        default:
          break;
      }

      return (
        Number(second.dataset.cycleOrder || 0) -
        Number(first.dataset.cycleOrder || 0)
      );
    }

    function applyCycleView() {
      closeCyclePanels();
      const visibleItems = cycleItems
        .filter(cycleItemMatches)
        .sort(compareCycleItems);
      const visibleSet = new Set(visibleItems);

      if (cycleList) cycleList.append(...visibleItems);
      cycleItems.forEach((item, index) => {
        item.getAnimations().forEach((animation) => {
          if (animation.id === "cycle-filter") animation.cancel();
        });

        const visible = visibleSet.has(item);
        if (visible) {
          item.hidden = false;
          if (!supportsWebAnimations || reduceMotion) return;
          const animation = item.animate(
            [
              {
                opacity: 0,
                transform: "translate3d(0, 8px, 0) scale(0.99)",
              },
              {
                opacity: 1,
                transform: "translate3d(0, 0, 0) scale(1)",
              },
            ],
            {
              duration: 300,
              delay: Math.min(index * 24, 120),
              easing: "cubic-bezier(0.22, 1, 0.36, 1)",
              fill: "backwards",
            },
          );
          animation.id = "cycle-filter";
          return;
        }

        if (item.hidden) return;
        if (!supportsWebAnimations || reduceMotion) {
          item.hidden = true;
          return;
        }

        const animation = item.animate(
          [
            { opacity: 1, transform: "translate3d(0, 0, 0) scale(1)" },
            { opacity: 0, transform: "translate3d(0, -4px, 0) scale(0.99)" },
          ],
          {
            duration: 160,
            easing: "cubic-bezier(0.4, 0, 1, 1)",
            fill: "forwards",
          },
        );
        animation.id = "cycle-filter";
        animation.onfinish = () => {
          if (!cycleItemMatches(item)) {
            item.hidden = true;
            animation.cancel();
          }
        };
      });
      if (visibleCountLabel) {
        visibleCountLabel.textContent = String(visibleItems.length);
      }
      if (emptyFilter) {
        emptyFilter.hidden = visibleItems.length > 0;
      }
    }

    filterButtons.forEach((button) => {
      button.addEventListener("click", () => {
        const filter = button.dataset.cycleFilter;
        filterButtons.forEach((item) => {
          const selected = item === button;
          item.classList.toggle("is-active", selected);
          item.setAttribute("aria-pressed", String(selected));
        });
        currentCycleFilter = filter;
        applyCycleView();
      });
    });
    cycleSearch?.addEventListener("input", () => {
      currentCycleQuery = cycleSearch.value
        .trim()
        .toLocaleLowerCase("zh-CN");
      applyCycleView();
    });
    cycleSort?.addEventListener("change", () => {
      currentCycleSort = cycleSort.value;
      applyCycleView();
    });

    manageButtons.forEach((button) => {
      button.addEventListener("click", () => {
        const item = button.closest(".cycle-item");
        const control = document.getElementById(button.getAttribute("aria-controls"));
        const trigger = button;
        if (!item || !control) return;

        const willOpen = !item.classList.contains("is-managing");
        closeCyclePanels(item);
        setCyclePanelState(item, control, trigger, willOpen);
      });
    });

    document.querySelectorAll("[data-confirm-delete]").forEach((form) => {
      form.addEventListener("submit", (event) => {
        const title = form.dataset.cycleTitle || "此周期";
        confirmFormSubmission(event, {
          title: "删除周期？",
          description: `删除“${title}”后无法恢复，相关访问码和周期数据会一并移除。`,
          kicker: "CYCLE / DELETE",
          confirmLabel: "删除周期",
          tone: "danger",
        });
      });
    });

    document.querySelectorAll("[data-confirm-segment-delete]").forEach((button) => {
      button.addEventListener("click", async (event) => {
        event.preventDefault();
        const form = button.form;
        if (!form) return;
        const title = button.dataset.segmentTitle || "此周期";
        const start = button.dataset.segmentStart || "";
        const end = button.dataset.segmentEnd || "";
        const confirmed = await showAppConfirm({
          title: "删除此周期？",
          description: `“${title}”（${start} 至 ${end}）删除后无法恢复，这些日期将由前一周期接管。`,
          kicker: "CYCLE / DELETE",
          confirmLabel: "删除此周期",
          tone: "danger",
        });
        if (!confirmed || !button.isConnected || button.form !== form) return;
        form.requestSubmit(button);
      });
    });
  }

  if (page === "employee") {
    initEmployee();
    initEmployeeLogoutChoice();
  }
  if (page === "admin" || page === "admin-preview") initAdmin();
})();
