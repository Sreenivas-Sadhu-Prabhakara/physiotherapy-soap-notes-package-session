/* Physiotherapy SOAP Notes & Package-Session Tracker — the local interface.
 *
 * Every rule lives in the Go package behind /api: sessions left, which
 * package a visit draws on, flags, progress, utilisation. This file only
 * reads the answers and draws them, so there is no second copy of the rules
 * to drift.
 *
 * Everything is built with createElement and textContent, never innerHTML:
 * a note is whatever the therapist typed, and it goes into the page as text. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function add(parent) {
    for (var i = 1; i < arguments.length; i++) if (arguments[i]) parent.appendChild(arguments[i]);
    return parent;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function val(id) { return byId(id).value.trim(); }
  function num(id) { var v = byId(id).value.trim(); return v === "" ? 0 : parseInt(v, 10); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
    if (message) box.scrollIntoView({ block: "nearest" });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool answered " + response.status));
        return payload;
      }, function () { throw new Error("the tool answered " + response.status + " with something unreadable"); });
    });
  }
  function q(params) {
    return "?" + Object.keys(params).filter(function (k) { return params[k] !== undefined && params[k] !== ""; })
      .map(function (k) { return encodeURIComponent(k) + "=" + encodeURIComponent(params[k]); }).join("&");
  }
  function option(value, label) { var o = el("option", null, label); o.value = String(value); return o; }
  function chip(text, level) { return el("span", "chip " + (level || ""), text); }
  function button(text, cls, onClick) {
    var b = el("button", "btn " + (cls || "ghost") + " small", text);
    b.type = "button";
    b.addEventListener("click", onClick);
    return b;
  }
  function labelled(labelText, control) {
    var f = el("div", "field");
    var l = el("label", null, labelText);
    if (!control.id) control.id = "f" + Math.random().toString(36).slice(2);
    l.htmlFor = control.id;
    return add(f, l, control);
  }

  /* ---------- state ---------- */

  var S = null;           // last /api/state
  var openRecord = 0;     // patient id whose record is open
  var lastRecord = null;

  function patientLabel(p) { return p.name + (p.fileNo ? " · " + p.fileNo : "") + " · #" + p.id; }
  function patientName(id) {
    for (var i = 0; S && i < S.patients.length; i++) if (S.patients[i].id === id) return S.patients[i].name;
    return "patient #" + id;
  }

  function fillPatients(select, placeholder) {
    var keep = select.value;
    clear(select);
    select.appendChild(option("", placeholder || "Choose a patient"));
    S.patients.forEach(function (p) { select.appendChild(option(p.id, patientLabel(p))); });
    select.value = keep;
    if (select.value !== keep) select.value = "";
  }
  function fillTherapists(select) {
    var keep = select.value;
    clear(select);
    select.appendChild(option("", S.therapists.length ? "Choose a therapist" : "Add a therapist first (Therapists tab)"));
    S.therapists.forEach(function (t) { select.appendChild(option(t.id, t.name)); });
    select.value = keep;
    if (select.value !== keep) select.value = "";
  }

  // A date field shows today until the user changes it. "Today" is re-read
  // from the tool each time a form is opened, so a page left open overnight
  // does not offer yesterday.
  function touchable(id) {
    byId(id).addEventListener("input", function () { byId(id).dataset.touched = "1"; });
  }
  function setToday(id, force) {
    var f = byId(id);
    if (force || !f.dataset.touched || !f.value) { f.value = S.today; delete f.dataset.touched; }
    f.max = S.today;
  }
  ["v-date", "a-date", "k-starts", "h-date", "t-from", "alerts-asof"].forEach(touchable);

  function loadState() {
    return api("GET", "api/state").then(function (s) {
      S = s;
      byId("data-file").textContent = s.dataFile;
      byId("data-file-full").textContent = s.dataFile;
      fillPatients(byId("rec-patient"), "Choose a patient to open");
      ["v-patient", "a-patient", "k-patient", "h-patient"].forEach(function (id) { fillPatients(byId(id)); });
      ["v-therapist", "a-therapist", "h-therapist"].forEach(function (id) { fillTherapists(byId(id)); });
      var tof = byId("t-of"), keep = tof.value;
      clear(tof);
      tof.appendChild(option("0", "A new therapist"));
      s.therapists.forEach(function (t) { tof.appendChild(option(t.id, "Change " + t.name + " (now " + t.slotsPerWeek + " a week from " + t.from + ")")); });
      tof.value = keep || "0";
      if (tof.value !== (keep || "0")) tof.value = "0";
      byId("k-currency").textContent = s.settings.currency;
      byId("v-currency").textContent = s.settings.currency;
      byId("k-price").placeholder = s.settings.currency === "PHP" ? "8500.00" : "12000.00";
      return s;
    });
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  var current = "alerts";
  function show(name) {
    current = name;
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
    return loadState().then(function () {
      if (name === "alerts") { setToday("alerts-asof"); byId("alerts-asof").removeAttribute("max"); drawAlerts(); }
      if (name === "visit") { setToday("v-date"); visitContext(); }
      if (name === "assess") { setToday("a-date"); if (!byId("a-rows").children.length) measureRow(); }
      if (name === "package") { setToday("k-starts"); byId("k-starts").removeAttribute("max"); packageContext(); }
      if (name === "hep") { setToday("h-date"); if (!byId("h-rows").children.length) exerciseRow(); }
      if (name === "team") { setToday("t-from"); byId("t-from").removeAttribute("max"); teamDefaults(); }
      if (name === "data") drawSettings();
      if (name === "patients" && openRecord) drawRecord(openRecord);
    }).catch(fail);
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });

  /* ---------- alerts ---------- */

  function drawAlerts() {
    api("GET", "api/alerts" + q({ asOf: val("alerts-asof") })).then(function (b) {
      var base = byId("alerts-base"), rows = byId("alerts-rows"), none = byId("alerts-nopkg");
      clear(base); clear(rows); clear(none);
      add(base,
        el("p", null, "Checked " + b.checkedPatients + " patient(s) and " + b.livePackages + " live package(s) as of " + b.asOf + "."),
        el("p", "hint", "Warnings: " + b.lowSessions + " or fewer sessions left; a package lapsing within " + b.expiryWarnDays + " days."));
      if (!b.patients) {
        rows.appendChild(el("p", "empty", "No patients on record yet, so there is nothing to check. Add patients and packages first."));
      } else if (!b.rows.length) {
        rows.appendChild(el("p", "allclear", "None of the " + b.checkedPatients + " patient(s) needs attention on " + b.asOf + " by the warnings above. This covers only what is recorded here."));
      }
      b.rows.forEach(function (r) { rows.appendChild(alertCard(r)); });
      if (!b.noPackage.length) none.appendChild(el("p", "empty", "Every patient has at least one package on record."));
      var ul = el("ul", "plist");
      b.noPackage.forEach(function (r) { ul.appendChild(patientLink(r.patientId, r.name + (r.fileNo ? " · " + r.fileNo : ""))); });
      if (b.noPackage.length) none.appendChild(ul);
    }).catch(fail);
  }
  function alertCard(r) {
    var card = el("div", "arow " + r.level);
    var head = el("div", "ahead");
    add(head, el("strong", null, r.name + (r.fileNo ? " · " + r.fileNo : "")),
      chip(r.uncovered ? r.uncovered + " visit(s) not covered" : (r.usable + " session(s) usable"), r.level === "red" ? "red" : "amber"));
    var ul = el("ul", "reasons");
    r.reasons.forEach(function (t) { ul.appendChild(el("li", null, t)); });
    return add(card, head, ul, button("Open the record", "ghost", function () { openPatient(r.patientId); }));
  }
  function patientLink(id, text) {
    var li = el("li");
    var b = el("button", "linkish", text);
    b.type = "button";
    b.addEventListener("click", function () { openPatient(id); });
    return add(li, b);
  }
  byId("alerts-asof").addEventListener("change", drawAlerts);

  /* ---------- patients ---------- */

  function openPatient(id) {
    openRecord = id;
    byId("rec-patient").value = String(id);
    show("patients");
  }
  byId("rec-patient").addEventListener("change", function () {
    openRecord = parseInt(byId("rec-patient").value, 10) || 0;
    if (openRecord) drawRecord(openRecord); else byId("record").hidden = true;
  });
  byId("patient-search").addEventListener("input", function () {
    var needle = fold(val("patient-search")), list = byId("patient-matches");
    clear(list);
    if (!needle) return;
    var hits = S.patients.filter(function (p) {
      return fold(p.name).indexOf(needle) >= 0 || (p.fileNo && fold(p.fileNo).indexOf(needle) >= 0) || (p.phone && p.phone.indexOf(needle) >= 0);
    }).slice(0, 20);
    if (!hits.length) list.appendChild(el("li", "empty", "No patient matches. Add them below."));
    hits.forEach(function (p) { list.appendChild(patientLink(p.id, patientLabel(p))); });
  });
  function fold(s) { return String(s || "").toLowerCase().replace(/[^a-z0-9\u0080-\uffff]/g, ""); }

  function resetPatientForm() {
    byId("patient-form").reset();
    byId("pf-of").value = "0";
    byId("pform-title").textContent = "Add a patient";
    byId("pf-submit").textContent = "Add this patient";
  }
  byId("pf-cancel").addEventListener("click", resetPatientForm);
  byId("rec-edit").addEventListener("click", function () {
    if (!lastRecord) return;
    var p = lastRecord.patient;
    byId("pf-of").value = String(lastRecord.id);
    byId("pf-name").value = p.name; byId("pf-file").value = p.fileNo;
    byId("pf-phone").value = p.phone; byId("pf-condition").value = p.condition;
    byId("pform-title").textContent = "Update the details of " + p.name;
    byId("pf-submit").textContent = "Save as a new version";
    byId("pf-name").focus();
  });
  byId("patient-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var entry = { kind: "patient", patient: { of: num("pf-of"), name: val("pf-name"), fileNo: val("pf-file"), phone: val("pf-phone"), condition: val("pf-condition"), duplicateOk: byId("pf-dup").checked } };
    api("POST", "api/entry", { entry: entry }).then(function (out) {
      var id = entry.patient.of || out.entry.id;
      resetPatientForm();
      openPatient(id);
      setTimeout(function () { flash("Saved " + entry.patient.name + ".", "ok"); }, 0);
    }).catch(fail);
  });

  function drawRecord(id) {
    return api("GET", "api/patient" + q({ id: id })).then(function (r) {
      lastRecord = r;
      byId("record").hidden = false;
      byId("rec-name").textContent = r.patient.name;
      byId("rec-meta").textContent = [r.patient.fileNo && "File " + r.patient.fileNo, r.patient.phone ? "+" + r.patient.phone : "no phone recorded",
        r.patient.condition, "#" + r.id].filter(Boolean).join(" · ");
      drawWallet(r);
      drawProgress(r.progress);
      drawVisits(r);
      drawPlans(r);
      drawAssessments(r);
      var v = byId("rec-versions");
      clear(v);
      r.versions.forEach(function (ver, i) {
        var p = ver.patient;
        v.appendChild(el("p", "hint", (i === 0 ? "First recorded " : "Updated ") + ver.recordedAt + " (entry #" + ver.entryId + "): " +
          [p.name, p.fileNo, p.phone && "+" + p.phone, p.condition].filter(Boolean).join(" · ")));
      });
    }).catch(fail);
  }

  function walletSummary(w) {
    var box = el("div", "wallet-sum");
    add(box, el("div", "big", w.usable + " session(s) usable on " + w.asOf));
    if (w.uncovered.length) box.appendChild(el("p", "leak", w.uncovered.length + " visit(s) were recorded as \"from a package\" but no package covered them. Collect payment for them, or sell a package whose dates cover them."));
    if (w.reasons.length) {
      var ul = el("ul", "reasons");
      w.reasons.forEach(function (t) { ul.appendChild(el("li", null, t)); });
      box.appendChild(ul);
    }
    return box;
  }
  var flagText = { "exhausted": ["all sessions used", "red"], "expired-unused": ["lapsed with sessions unused", "red"], "expiring": ["lapses soon", "amber"], "low": ["few sessions left", "amber"], "not-started": ["not started yet", ""] };
  function drawWallet(r) {
    var box = byId("rec-wallet"), w = r.wallet;
    clear(box);
    box.appendChild(walletSummary(w));
    if (!w.packages.length) box.appendChild(el("p", "empty", "No package on record for this patient."));
    var grid = el("div", "pkgs");
    w.packages.forEach(function (p) {
      var card = el("div", "pkg" + (p.voided ? " voided" : ""));
      var head = el("div", "ahead");
      add(head, el("strong", null, p.name + " · #" + p.id));
      if (p.voided) head.appendChild(chip("voided", ""));
      p.flags.forEach(function (f) { head.appendChild(chip(flagText[f][0], flagText[f][1])); });
      card.appendChild(head);
      var dl = el("dl", "facts");
      fact(dl, "Used", p.voided ? "—" : p.used + " of " + p.sessions);
      fact(dl, "Left", p.voided ? "—" : String(p.remaining));
      fact(dl, "Usable", p.startsOn + " to " + (p.validUntil || "no end date"));
      fact(dl, "Price", p.price);
      if (!p.voided) fact(dl, "Unused value", p.remainingValue + " (pro rata, rounded half up to the nearest " + (p.currency === "PHP" ? "centavo" : "paisa") + ")");
      card.appendChild(dl);
      if (p.voided) card.appendChild(el("p", "hint", "Voided: " + p.voidReason));
      else card.appendChild(voidControl(p.id, "package", "Void this package"));
      grid.appendChild(card);
    });
    box.appendChild(grid);
  }
  function fact(dl, k, v) { var d = el("div"); add(d, el("dt", null, k), el("dd", null, v)); dl.appendChild(d); }

  var verdictText = { better: ["better", "green"], worse: ["worse", "red"], same: ["no change", ""], single: ["one reading", ""], "not-compared": ["not compared", "amber"] };
  function drawProgress(trends) {
    var box = byId("rec-progress");
    clear(box);
    if (!trends.length) { box.appendChild(el("p", "empty", "No assessments recorded yet.")); return; }
    var list = el("div", "trends");
    trends.forEach(function (t) {
      var card = el("div", "trend");
      var head = el("div", "ahead");
      add(head, el("strong", null, t.label), chip(verdictText[t.verdict][0], verdictText[t.verdict][1]));
      if (t.change) head.appendChild(el("span", "change", t.change));
      card.appendChild(head);
      card.appendChild(el("p", "readings", t.readings.map(function (x) { return x.value + " (" + x.date + ")"; }).join("  →  ")));
      if (t.spelled.length > 1) card.appendChild(el("p", "hint", "Typed as: " + t.spelled.join(" / ") + ". Read as one measure."));
      card.appendChild(el("p", "hint", t.why));
      list.appendChild(card);
    });
    box.appendChild(list);
  }

  var payText = { "package": "from a package", "separate": "paid separately", "no-charge": "no charge" };
  function drawVisits(r) {
    var box = byId("rec-visits");
    clear(box);
    if (!r.visits.length) { box.appendChild(el("p", "empty", "No visits recorded yet.")); return; }
    r.visits.forEach(function (v) {
      var card = el("div", "visit" + (v.voided ? " voided" : ""));
      var head = el("div", "ahead");
      add(head, el("strong", null, v.date + " · " + v.therapist), el("span", "hint", "#" + v.id + " · recorded " + v.recordedAt));
      if (v.voided) head.appendChild(chip("voided", ""));
      else if (v.payAs === "package" && !v.packageId) head.appendChild(chip("not covered by any package", "red"));
      else if (v.payAs === "package") head.appendChild(chip(v.package + " #" + v.packageId, ""));
      else head.appendChild(chip(payText[v.payAs] + (v.amount ? " " + v.amount : ""), ""));
      if (!v.voided && v.missing.length) head.appendChild(chip("incomplete: " + v.missing.join(", "), "amber"));
      if (v.amended) head.appendChild(chip("amended", ""));
      card.appendChild(head);
      card.appendChild(soapList(v.note));
      if (v.voided) card.appendChild(el("p", "hint", "Voided: " + v.voidReason));
      if (v.addenda.length) {
        var d = el("details", "history");
        d.appendChild(el("summary", null, "Original note and " + v.addenda.length + " amendment(s)"));
        add(d, el("p", "hint", "Original, recorded " + v.recordedAt), soapList(v.original));
        v.addenda.forEach(function (a) {
          add(d, el("p", "hint", "Amendment #" + a.id + ", recorded " + a.recordedAt + (a.voided ? " (voided)" : "") + ": " + a.reason), soapList(a.note));
          if (!a.voided && !v.voided) d.appendChild(voidControl(a.id, "amendment", "Void this amendment"));
        });
        card.appendChild(d);
      }
      if (!v.voided) {
        var acts = el("div", "acts noprint");
        acts.appendChild(button("Amend the note", "ghost", function () { amendForm(card, v); }));
        acts.appendChild(voidControl(v.id, "visit", "Void this visit"));
        card.appendChild(acts);
      }
      box.appendChild(card);
    });
  }
  function soapList(n) {
    var dl = el("dl", "soap");
    [["S", n.s], ["O", n.o], ["A", n.a], ["P", n.p]].forEach(function (x) {
      var d = el("div");
      add(d, el("dt", null, x[0]), el("dd", x[1] ? null : "missing", x[1] || "not written"));
      dl.appendChild(d);
    });
    return dl;
  }
  function amendForm(card, v) {
    if (card.querySelector(".amend")) return;
    var f = el("div", "amend noprint");
    var boxes = {};
    [["s", "S · Subjective"], ["o", "O · Objective"], ["a", "A · Assessment"], ["p", "P · Plan"]].forEach(function (x) {
      var t = el("textarea"); t.rows = 2; t.value = v.note[x[0]]; boxes[x[0]] = t;
      f.appendChild(labelled(x[1], t));
    });
    var reason = el("input"); reason.type = "text"; reason.placeholder = "Completed the note after the session";
    f.appendChild(labelled("Why it is being amended", reason));
    var row = el("div", "btnrow tight");
    row.appendChild(button("Save the amendment", "primary", function () {
      api("POST", "api/entry", { entry: { kind: "addendum", addendum: { target: v.id, reason: reason.value, note: { s: boxes.s.value, o: boxes.o.value, a: boxes.a.value, p: boxes.p.value } } } })
        .then(function () { return drawRecord(openRecord); }).then(function () { flash("Amendment saved. The original note is kept in the record.", "ok"); }).catch(fail);
    }));
    row.appendChild(button("Cancel", "ghost", function () { card.removeChild(f); }));
    f.appendChild(row);
    card.appendChild(f);
  }

  // A void is shown first as a preview of every visit whose package changes.
  function voidControl(target, what, text) {
    var wrap = el("div", "voidctl noprint");
    var open = button(text, "ghost danger", function () {
      wrap.removeChild(open);
      var reason = el("input"); reason.type = "text"; reason.placeholder = "Recorded against the wrong patient";
      wrap.appendChild(labelled("Why this " + what + " is being voided", reason));
      var out = el("div");
      var row = el("div", "btnrow tight");
      row.appendChild(button("Check what this changes", "ghost", function () {
        var entry = { kind: "void", void: { target: target, reason: reason.value } };
        api("POST", "api/preview", { entry: entry }).then(function (res) {
          clear(out);
          out.appendChild(changeList(res.changes, "No other visit changes package because of this."));
          var confirm = el("div", "btnrow tight");
          confirm.appendChild(button("Void it", "primary", function () {
            api("POST", "api/entry", { entry: entry }).then(function (saved) {
              return loadState().then(function () { return drawRecord(openRecord); }).then(function () {
                flash("Voided #" + target + ". It stays in the record, marked." + (saved.changes.length ? " " + saved.changes.length + " other visit(s) changed package." : ""), "ok");
              });
            }).catch(fail);
          }));
          out.appendChild(confirm);
        }).catch(fail);
      }));
      row.appendChild(button("Cancel", "ghost", function () { drawRecord(openRecord); }));
      add(wrap, row, out);
    });
    wrap.appendChild(open);
    return wrap;
  }
  function changeList(changes, emptyText) {
    if (!changes.length) return el("p", "hint", emptyText);
    var box = el("div", "changes");
    box.appendChild(el("p", null, changes.length + " other visit(s) already recorded change package:"));
    var ul = el("ul", "reasons");
    changes.forEach(function (c) {
      ul.appendChild(el("li", null, "Visit #" + c.visitId + " on " + c.date + " (" + c.patient + "): " + c.from + " → " + c.to));
    });
    box.appendChild(ul);
    return box;
  }

  var statusText = { prepared: ["prepared, not marked sent", "amber"], "marked-sent": ["marked sent by you", "green"], superseded: ["superseded by a newer plan", ""], voided: ["voided", ""] };
  function drawPlans(r) {
    var box = byId("rec-plans");
    clear(box);
    if (!r.plans.length) { box.appendChild(el("p", "empty", "No home-exercise plan yet.")); return; }
    r.plans.forEach(function (h) {
      var card = el("div", "plan" + (h.current ? " current" : ""));
      card.id = "plan-" + h.id;
      var head = el("div", "ahead");
      add(head, el("strong", null, h.date + " · " + h.therapist), chip(statusText[h.status][0], statusText[h.status][1]));
      card.appendChild(head);
      var pre = el("pre", "message", h.message);
      pre.tabIndex = 0;
      card.appendChild(pre);
      h.sent.forEach(function (s) {
        card.appendChild(el("p", "hint", (s.voided ? "(voided) " : "") + "You marked it given by " + s.channel + " on " + s.sentOn + " (recorded " + s.recordedAt + "). The tool cannot see whether it arrived."));
      });
      if (h.voided) card.appendChild(el("p", "hint", "Voided: " + h.voidReason));
      if (h.current) {
        var row = el("div", "btnrow tight noprint");
        if (h.whatsapp) {
          var a = el("a", "btn primary small", "Open in WhatsApp");
          a.href = h.whatsapp; a.target = "_blank"; a.rel = "noopener noreferrer";
          row.appendChild(a);
        } else {
          row.appendChild(el("span", "hint", "No mobile number with country code on record, so no WhatsApp link. Update the patient's details to add one."));
        }
        row.appendChild(button("Copy the text", "ghost", function () {
          (navigator.clipboard ? navigator.clipboard.writeText(h.message) : Promise.reject(new Error("no clipboard")))
            .then(function () { flash("Copied. Paste it into your own message.", "ok"); })
            .catch(function () { var range = document.createRange(); range.selectNodeContents(pre); var sel = window.getSelection(); sel.removeAllRanges(); sel.addRange(range); flash("Selected: copy it with your keyboard."); });
        }));
        row.appendChild(button("Print this sheet", "ghost", function () { printPlan(card); }));
        card.appendChild(row);
        card.appendChild(sentControl(h));
        card.appendChild(voidControl(h.id, "plan", "Void this plan"));
      }
      box.appendChild(card);
    });
  }
  function sentControl(h) {
    var f = el("div", "sentctl noprint");
    var ch = el("select");
    [["whatsapp", "WhatsApp"], ["sms", "SMS"], ["printed", "Printed and handed over"], ["in-person", "Shown in person"], ["other", "Other"]].forEach(function (x) { ch.appendChild(option(x[0], x[1])); });
    var day = el("input"); day.type = "date"; day.value = S.today; day.max = S.today; day.min = h.date;
    var row = el("div", "row2");
    add(row, labelled("How you gave it", ch), labelled("On", day));
    f.appendChild(row);
    f.appendChild(button("I have given it to the patient", "ghost", function () {
      api("POST", "api/entry", { entry: { kind: "hep-sent", hepSent: { hepId: h.id, channel: ch.value, sentOn: day.value } } })
        .then(function () { return drawRecord(openRecord); }).then(function () { flash("Marked as given, on your word.", "ok"); }).catch(fail);
    }));
    return f;
  }
  function printPlan(card) {
    document.body.classList.add("print-plan");
    card.classList.add("printme");
    window.print();
    setTimeout(function () { document.body.classList.remove("print-plan"); card.classList.remove("printme"); }, 500);
  }

  var kindText = { rom: "ROM", mmt: "MMT", pain: "Pain 0–10", score: "Score" };
  function drawAssessments(r) {
    var box = byId("rec-assessments");
    clear(box);
    if (!r.assessments.length) { box.appendChild(el("p", "empty", "No assessments recorded yet.")); return; }
    r.assessments.forEach(function (a) {
      var card = el("div", "visit" + (a.voided ? " voided" : ""));
      var head = el("div", "ahead");
      add(head, el("strong", null, a.date + " · " + a.therapist), el("span", "hint", "#" + a.id + " · recorded " + a.recordedAt));
      if (a.voided) head.appendChild(chip("voided", ""));
      card.appendChild(head);
      var ul = el("ul", "measures");
      a.measures.forEach(function (m) {
        ul.appendChild(el("li", null, kindText[m.kind] + " · " + m.name + (m.side ? " (" + m.side + ")" : "") + ": " + m.value + (m.kind === "rom" ? "°" : "") + (m.kind === "score" ? " (" + m.better + " is better)" : "")));
      });
      card.appendChild(ul);
      if (a.voided) card.appendChild(el("p", "hint", "Voided: " + a.voidReason));
      else card.appendChild(voidControl(a.id, "assessment", "Void this assessment"));
      box.appendChild(card);
    });
  }
  byId("rec-print").addEventListener("click", function () { window.print(); });

  /* ---------- record a visit ---------- */

  function visitContext() {
    var box = byId("v-context"), id = parseInt(byId("v-patient").value, 10);
    clear(box);
    if (!id) return;
    api("GET", "api/patient" + q({ id: id })).then(function (r) {
      clear(box);
      var c = el("div", "context");
      c.appendChild(walletSummary(r.wallet));
      if (r.lastPlan) {
        c.appendChild(el("p", "hint", "Plan from the last visit, for reference only (it is not copied into this note):"));
        c.appendChild(el("p", "lastplan", r.lastPlan));
      }
      box.appendChild(c);
    }).catch(fail);
  }
  byId("v-patient").addEventListener("change", function () {
    // A note typed for one patient must not be saved against the next.
    var had = ["v-s", "v-o", "v-a", "v-p"].some(function (id) { return byId(id).value.trim() !== ""; });
    ["v-s", "v-o", "v-a", "v-p"].forEach(function (id) { byId(id).value = ""; });
    byId("v-second").checked = false;
    if (had) flash("The note was cleared because the patient changed.");
    setToday("v-date");
    visitContext();
  });
  byId("v-pay").addEventListener("change", function () {
    byId("v-amount-field").hidden = byId("v-pay").value !== "separate";
    byId("v-amount").value = "";
  });
  byId("visit-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var pid = parseInt(byId("v-patient").value, 10);
    var entry = { kind: "visit", visit: { patientId: pid || 0, therapistId: parseInt(byId("v-therapist").value, 10) || 0, date: val("v-date"),
      payAs: byId("v-pay").value, secondSameDay: byId("v-second").checked,
      note: { s: byId("v-s").value, o: byId("v-o").value, a: byId("v-a").value, p: byId("v-p").value } } };
    api("POST", "api/entry", { entry: entry, amount: val("v-amount") }).then(function (out) {
      var res = byId("v-result");
      clear(res);
      var box = el("div", "context");
      var v = out.entry.visit, w = out.wallet;
      var covered = v.payAs !== "package" || w.uncovered.indexOf(out.entry.id) < 0;
      box.appendChild(el("p", covered ? "okline" : "leak",
        "Saved visit #" + out.entry.id + " for " + patientName(pid) + " on " + v.date + ". " +
        (v.payAs !== "package" ? "It does not draw on a package." : covered ? "A session was taken from the package." : "No package covered this date: the visit is NOT covered. Collect payment, or sell a package that covers it.")));
      box.appendChild(walletSummary(w));
      box.appendChild(changeList(out.changes, ""));
      res.appendChild(box);
      ["v-s", "v-o", "v-a", "v-p", "v-amount"].forEach(function (id) { byId(id).value = ""; });
      byId("v-second").checked = false;
      setToday("v-date", true);
      visitContext();
      flash("Visit saved.", "ok");
    }).catch(fail);
  });

  /* ---------- assessment ---------- */

  function measureRow() {
    var row = el("div", "mrow");
    var kind = el("select");
    [["rom", "Range of motion (°)"], ["mmt", "Muscle test (MRC 0–5)"], ["pain", "Pain (0–10)"], ["score", "Other score"]].forEach(function (x) { kind.appendChild(option(x[0], x[1])); });
    var name = el("input"); name.type = "text"; name.placeholder = "Knee flexion";
    var side = el("select");
    [["", "No side"], ["L", "Left"], ["R", "Right"]].forEach(function (x) { side.appendChild(option(x[0], x[1])); });
    var value = el("input"); value.type = "text"; value.inputMode = "decimal"; value.placeholder = "95";
    var better = el("select");
    [["", "Which is better?"], ["higher", "Higher is better"], ["lower", "Lower is better"]].forEach(function (x) { better.appendChild(option(x[0], x[1])); });
    function sync() {
      var k = kind.value;
      better.disabled = k !== "score";
      if (k !== "score") better.value = "";
      name.placeholder = { rom: "Knee flexion", mmt: "Quadriceps", pain: "Pain at rest", score: "ODI %" }[k];
      value.placeholder = { rom: "95", mmt: "4-", pain: "6", score: "34" }[k];
    }
    kind.addEventListener("change", function () { value.value = ""; sync(); }); // a value typed for one kind means nothing in another
    sync();
    row._read = function () { return { kind: kind.value, name: name.value, side: side.value, value: value.value, better: better.value }; };
    row._empty = function () { return !name.value.trim() && !value.value.trim(); };
    add(row, labelled("Kind", kind), labelled("Measure", name), labelled("Side", side), labelled("Value", value), labelled("Direction", better));
    var rm = button("Remove", "ghost", function () { row.parentNode.removeChild(row); });
    row.appendChild(rm);
    byId("a-rows").appendChild(row);
  }
  byId("a-add").addEventListener("click", measureRow);
  byId("assess-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var rows = Array.prototype.slice.call(byId("a-rows").children);
    var measures = rows.filter(function (r) { return !r._empty(); }).map(function (r) { return r._read(); });
    var entry = { kind: "assessment", assessment: { patientId: parseInt(byId("a-patient").value, 10) || 0, therapistId: parseInt(byId("a-therapist").value, 10) || 0, date: val("a-date"), measures: measures } };
    api("POST", "api/entry", { entry: entry }).then(function (out) {
      clear(byId("a-rows")); measureRow();
      setToday("a-date", true);
      flash("Assessment #" + out.entry.id + " saved with " + out.entry.assessment.measures.length + " measurement(s). Progress is on the patient's record.", "ok");
    }).catch(fail);
  });
  byId("a-patient").addEventListener("change", function () { clear(byId("a-rows")); measureRow(); setToday("a-date"); });

  /* ---------- package ---------- */

  function packageContext() {
    var box = byId("k-context"), id = parseInt(byId("k-patient").value, 10);
    clear(box);
    if (!id) return;
    api("GET", "api/patient" + q({ id: id })).then(function (r) { clear(box); box.appendChild(add(el("div", "context"), walletSummary(r.wallet))); }).catch(fail);
  }
  byId("k-patient").addEventListener("change", packageContext);
  byId("package-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var entry = { kind: "package", package: { patientId: parseInt(byId("k-patient").value, 10) || 0, name: val("k-name"), sessions: num("k-sessions"), startsOn: val("k-starts"), validUntil: val("k-until") } };
    var typed = val("k-price");
    api("POST", "api/entry", { entry: entry, price: typed }).then(function (out) {
      var p = out.entry.package;
      byId("package-form").reset();
      setToday("k-starts", true);
      flash("Sold " + p.name + " to " + patientName(p.patientId) + ": " + p.sessions + " sessions for " + p.currency + " " + typed + "." + (out.changes.length ? " " + out.changes.length + " earlier visit(s) are now covered by it." : ""), "ok");
      packageContext();
    }).catch(fail);
  });

  /* ---------- home exercises ---------- */

  function exerciseRow() {
    var row = el("div", "xrow");
    var name = el("input"); name.type = "text"; name.placeholder = "Straight leg raise";
    function n(ph, max) { var i = el("input"); i.type = "number"; i.min = "0"; i.max = String(max); i.step = "1"; i.placeholder = ph; return i; }
    var sets = n("3", 20), reps = n("10", 200), hold = n("5", 600), per = n("2", 10);
    var notes = el("input"); notes.type = "text"; notes.placeholder = "Slowly, no pain";
    row._read = function () { return { name: name.value, sets: +sets.value || 0, reps: +reps.value || 0, holdSec: +hold.value || 0, perDay: +per.value || 0, notes: notes.value }; };
    row._empty = function () { return !name.value.trim(); };
    add(row, labelled("Exercise", name), labelled("Sets", sets), labelled("Reps", reps), labelled("Hold (s)", hold), labelled("Times a day", per), labelled("Notes", notes));
    row.appendChild(button("Remove", "ghost", function () { row.parentNode.removeChild(row); }));
    byId("h-rows").appendChild(row);
  }
  byId("h-add").addEventListener("click", exerciseRow);
  byId("h-patient").addEventListener("change", function () { setToday("h-date"); });
  byId("hep-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var rows = Array.prototype.slice.call(byId("h-rows").children);
    var pid = parseInt(byId("h-patient").value, 10) || 0;
    var entry = { kind: "hep", hep: { patientId: pid, therapistId: parseInt(byId("h-therapist").value, 10) || 0, date: val("h-date"),
      exercises: rows.filter(function (r) { return !r._empty(); }).map(function (r) { return r._read(); }), advice: byId("h-advice").value } };
    api("POST", "api/entry", { entry: entry }).then(function () {
      clear(byId("h-rows")); exerciseRow(); byId("h-advice").value = "";
      openPatient(pid);
      setTimeout(function () { flash("Plan saved and prepared. It is not sent: use the link or the printed sheet below, then mark it given.", "ok"); }, 0);
    }).catch(fail);
  });

  /* ---------- therapists and utilisation ---------- */

  function teamDefaults() {
    if (!val("u-from")) {
      byId("u-from").value = S.today.slice(0, 8) + "01";
      byId("u-to").value = S.today;
    }
  }
  byId("t-of").addEventListener("change", function () {
    var id = parseInt(byId("t-of").value, 10);
    var t = S.therapists.filter(function (x) { return x.id === id; })[0];
    byId("t-name").value = t ? t.name : "";
    byId("t-slots").value = t ? t.slotsPerWeek : "";
    setToday("t-from", true); byId("t-from").removeAttribute("max");
  });
  byId("therapist-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var entry = { kind: "therapist", therapist: { of: num("t-of"), name: val("t-name"), slotsPerWeek: num("t-slots"), from: val("t-from"), duplicateOk: byId("t-dup").checked } };
    api("POST", "api/entry", { entry: entry }).then(function () {
      byId("therapist-form").reset();
      return loadState();
    }).then(function () { byId("t-of").value = "0"; setToday("t-from", true); byId("t-from").removeAttribute("max"); flash("Saved " + entry.therapist.name + ".", "ok"); }).catch(fail);
  });
  byId("u-run").addEventListener("click", function () {
    api("GET", "api/utilisation" + q({ from: val("u-from"), to: val("u-to") })).then(function (u) {
      var box = byId("util");
      clear(box);
      if (!u.rows.length) { box.appendChild(el("p", "empty", "No therapists on the list yet.")); return; }
      box.appendChild(el("p", "hint", u.from + " to " + u.to + ", " + u.days + " day(s), both days included."));
      var wrap = el("div", "tablewrap"); wrap.tabIndex = 0;
      var t = el("table", "breakdown util");
      var head = el("tr");
      ["Therapist", "Sessions", "Patients", "Slots available", "Utilisation", "Incomplete notes"].forEach(function (h, i) { head.appendChild(el("th", i ? "num" : null, h)); });
      add(t, add(el("thead"), head));
      var body = el("tbody");
      u.rows.concat([u.total]).forEach(function (r, i) {
        var tr = el("tr", i === u.rows.length ? "total" : null);
        [["Therapist", r.name], ["Sessions", r.sessions], ["Patients", r.patients], ["Slots available", r.capacity], ["Utilisation", r.utilisation || "not set"], ["Incomplete notes", r.incomplete]].forEach(function (c, j) {
          var td = el("td", j ? "num" : null, c[1]);
          td.setAttribute("data-label", c[0]);
          tr.appendChild(td);
        });
        body.appendChild(tr);
      });
      t.appendChild(body);
      wrap.appendChild(t);
      box.appendChild(wrap);
      u.rows.concat([u.total]).forEach(function (r) { if (r.capacityNote) box.appendChild(el("p", "hint", r.name + ": " + r.capacityNote)); });
    }).catch(fail);
  });

  /* ---------- settings ---------- */

  function drawSettings() {
    byId("s-clinic").value = S.settings.clinic;
    byId("s-currency").value = S.settings.currency;
    byId("s-low").value = S.settings.lowSessions;
    byId("s-warn").value = S.settings.expiryWarnDays;
  }
  byId("settings-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "api/settings", { clinic: val("s-clinic"), currency: byId("s-currency").value, lowSessions: num("s-low"), expiryWarnDays: num("s-warn") })
      .then(function (s) { S = s; drawSettings(); flash("Settings saved.", "ok"); }).catch(fail);
  });

  show("alerts");
})();
