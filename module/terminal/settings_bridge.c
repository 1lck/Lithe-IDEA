//go:build mottyplugin

#include "bridge.h"
#include <string.h>

typedef struct {
    Motty *m;
    const SettingsModel *model;
    const char *strings;
    uint32_t strings_len;
    const SettingsSpan *options;
    uint32_t shell_count;
    SettingsEvents *events;
    char *text_out;
    uint32_t text_cap;
    uint32_t *text_len;
} SettingsDraw;

static VivaStr span_str(const SettingsDraw *d, SettingsSpan sp) {
    if (sp.offset > d->strings_len || sp.len > d->strings_len - sp.offset) {
        return (VivaStr){"", 0, 0};
    }
    return (VivaStr){d->strings + sp.offset, sp.len, 0};
}

static VivaStatus draw_para(const SettingsDraw *d, VivaCtx ctx, uint32_t key, SettingsSpan sp,
                            float font_size, float weight, VivaColor color, int32_t max_lines) {
    VivaStr str = span_str(d, sp);
    uint32_t mask = VIVA_TEXT_FONT_SIZE | VIVA_TEXT_COLOR;
    if (weight != 0.0f) mask |= VIVA_TEXT_WEIGHT;
    VivaParagraphArgs a = {.size = sizeof a, .mask = mask, .key = key, .max_lines = max_lines,
        .text = &str, .font_size = font_size, .weight = weight, .color = color};
    return viva_paragraph(d->m->call, ctx, &a);
}

static VivaStatus apply_grow_text_layout(Motty *m, VivaCtx ctx) {
    VivaLayoutArgs l = {.size = sizeof l, .mask = VIVA_LAYOUT_GROW | VIVA_LAYOUT_MIN_WIDTH,
        .grow = 1.0f, .min_width = 0.0f};
    return viva_layout(m->call, ctx, &l);
}

static VivaStatus VIVA_CALL badge_children(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    return draw_para(d, ctx, 12, d->model->badge, 10.0f, 0.23f, d->model->badge_color, 0);
}

static VivaStatus VIVA_CALL header_children(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    VivaStatus rc = draw_para(d, ctx, 11, d->model->title, 18.0f, 0.23f, d->model->text_color, 0);
    if (rc != VIVA_OK) return rc;
    if (d->model->badge.len == 0) return VIVA_OK;
    VivaLayoutArgs l = {.size = sizeof l,
        .mask = VIVA_LAYOUT_SHRINK | VIVA_LAYOUT_PAD_TOP | VIVA_LAYOUT_PAD_BOTTOM |
                VIVA_LAYOUT_PAD_LEFT | VIVA_LAYOUT_PAD_RIGHT | VIVA_LAYOUT_ITEMS,
        .shrink = 0.0f, .pad_top = 2.0f, .pad_bottom = 2.0f, .pad_left = 6.0f, .pad_right = 6.0f,
        .items = VIVA_ALIGN_CENTER};
    rc = viva_layout(d->m->call, ctx, &l);
    if (rc != VIVA_OK) return rc;
    VivaStyleArgs st = {.size = sizeof st,
        .mask = VIVA_STYLE_RADIUS | VIVA_STYLE_BORDER_WIDTH | VIVA_STYLE_BORDER_COLOR,
        .border_color = d->model->badge_color, .border_width = 1.0f, .radius = 4.0f};
    rc = viva_style(d->m->call, ctx, &st);
    if (rc != VIVA_OK) return rc;
    return viva_row(d->m->call, ctx, 13, 0.0f, 0.0f, badge_children, d);
}

static VivaStatus draw_help(SettingsDraw *d, VivaCtx ctx, uint32_t key, SettingsSpan title, SettingsSpan help) {
    if (help.len == 0) return VIVA_OK;
    VivaStr text = span_str(d, help);
    VivaStatus rc = viva_tooltip(d->m->call, ctx, 0, text.data, text.len);
    if (rc != VIVA_OK) return rc;
    VivaLayoutArgs l = {.size = sizeof l, .mask = VIVA_LAYOUT_WIDTH | VIVA_LAYOUT_HEIGHT |
        VIVA_LAYOUT_PAD_LEFT | VIVA_LAYOUT_PAD_RIGHT | VIVA_LAYOUT_SHRINK, .width = 22.0f, .height = 22.0f};
    rc = viva_layout(d->m->call, ctx, &l);
    if (rc != VIVA_OK) return rc;
    VivaStyleArgs style = {.size = sizeof style, .mask = VIVA_STYLE_FOREGROUND,
        .foreground = d->model->accent_color};
    rc = viva_style(d->m->call, ctx, &style);
    if (rc != VIVA_OK) return rc;
    uint32_t clicked = 0;
    rc = viva_button_variant(d->m->call, ctx, key, VIVA_BUTTON_GHOST, "ⓘ", sizeof "ⓘ" - 1, &clicked);
    if (rc != VIVA_OK) return rc;
    if (clicked) d->m->settings_help_key = key;
    if (d->m->settings_help_key != key) return VIVA_OK;

    VivaStr label = span_str(d, title);
    VivaPopoverArgs panel = {.size = sizeof panel, .key = key, .anchor_key = key,
        .flags = VIVA_POPOVER_INSTANT, .open = 1, .width = 320.0f, .offset = 4.0f,
        .title = &label, .description = &text};
    uint32_t state = 0;
    rc = viva_popover(d->m->call, ctx, &panel, &state);
    if (!(state & VIVA_OVERLAY_OPEN)) d->m->settings_help_key = 0;
    return rc;
}

typedef struct {
    SettingsDraw *d;
    uint32_t key;
    SettingsSpan title, help;
} CardHeader;

static VivaStatus VIVA_CALL card_header_children(VivaCtx ctx, void *user) {
    CardHeader *h = user;
    VivaStatus rc = draw_para(h->d, ctx, h->key, h->title, 12.0f, 0.23f, h->d->model->muted_color, 0);
    if (rc != VIVA_OK) return rc;
    return draw_help(h->d, ctx, h->key + 1, h->title, h->help);
}

static VivaStatus draw_card_header(SettingsDraw *d, VivaCtx ctx, uint32_t key, SettingsSpan title, SettingsSpan help) {
    CardHeader h = {d, key, title, help};
    VivaLayoutArgs l = {.size = sizeof l, .mask = VIVA_LAYOUT_ITEMS, .items = VIVA_ALIGN_CENTER};
    VivaStatus rc = viva_layout(d->m->call, ctx, &l);
    if (rc != VIVA_OK) return rc;
    return viva_row(d->m->call, ctx, key, 0.0f, 4.0f, card_header_children, &h);
}

static VivaStatus draw_card_box(SettingsDraw *d, VivaCtx ctx, uint32_t key, float gap, VivaChildren body) {
    VivaLayoutArgs l = {.size = sizeof l,
        .mask = VIVA_LAYOUT_SHRINK | VIVA_LAYOUT_MIN_WIDTH | VIVA_LAYOUT_PAD_TOP |
                VIVA_LAYOUT_PAD_BOTTOM | VIVA_LAYOUT_PAD_LEFT | VIVA_LAYOUT_PAD_RIGHT | VIVA_LAYOUT_ITEMS,
        .shrink = 0.0f, .min_width = 0.0f,
        .pad_top = 7.0f, .pad_bottom = 7.0f, .pad_left = 14.0f, .pad_right = 14.0f,
        .items = VIVA_ALIGN_STRETCH};
    VivaStatus rc = viva_layout(d->m->call, ctx, &l);
    if (rc != VIVA_OK) return rc;
    VivaStyleArgs st = {.size = sizeof st,
        .mask = VIVA_STYLE_BACKGROUND | VIVA_STYLE_BORDER_COLOR | VIVA_STYLE_BORDER_WIDTH | VIVA_STYLE_RADIUS,
        .background = d->model->card_color, .border_color = d->model->line_color,
        .border_width = 0.5f, .radius = 8.0f};
    rc = viva_style(d->m->call, ctx, &st);
    if (rc != VIVA_OK) return rc;
    return viva_column(d->m->call, ctx, key, 0.0f, gap, body, d);
}

static VivaStatus VIVA_CALL shell_row_children(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    VivaStatus rc = apply_grow_text_layout(d->m, ctx);
    if (rc != VIVA_OK) return rc;
    rc = draw_para(d, ctx, 23, d->model->shell_label, 12.0f, 0.0f, d->model->text_color, 0);
    if (rc != VIVA_OK) return rc;

    VivaLayoutArgs sl = {.size = sizeof sl, .mask = VIVA_LAYOUT_WIDTH, .width = 200.0f};
    rc = viva_layout(d->m->call, ctx, &sl);
    if (rc != VIVA_OK) return rc;

    uint32_t n = d->shell_count;
    VivaStr stack_opts[32];
    VivaStr *opts = stack_opts;
    if (n > 32) {
        opts = calloc(n, sizeof *opts);
        if (!opts) return VIVA_ERR_INTERNAL;
    }
    for (uint32_t i = 0; i < n; ++i) {
        opts[i] = span_str(d, d->options[i]);
    }
    VivaStr lbl = span_str(d, d->model->shell_label);
    uint32_t flags = VIVA_CHOICE_SET_VALUE;
    if (!d->model->shells_loaded) flags |= VIVA_CHOICE_DISABLED;
    VivaChoiceArgs a = {.size = sizeof a, .key = 24, .flags = flags,
        .value = d->model->shell_index, .label = &lbl, .options = opts, .count = n,
        .owner = d->m->owner, .generation = d->m->generation};
    VivaChoiceState st = {.size = sizeof st};
    rc = viva_select(d->m->call, ctx, &a, &st);
    if (opts != stack_opts) free(opts);
    if (rc != VIVA_OK) return rc;
    if (st.flags & VIVA_CHOICE_CHANGED) {
        d->events->shell_changed = 1;
        d->events->shell_index = st.value;
    }
    return VIVA_OK;
}

static VivaStatus VIVA_CALL shell_card_body(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    VivaLayoutArgs l = {.size = sizeof l,
        .mask = VIVA_LAYOUT_HEIGHT | VIVA_LAYOUT_ITEMS | VIVA_LAYOUT_GAP,
        .height = 28.0f, .items = VIVA_ALIGN_CENTER, .gap = 8.0f};
    VivaStatus rc = viva_layout(d->m->call, ctx, &l);
    if (rc != VIVA_OK) return rc;
    return viva_row(d->m->call, ctx, 22, 0.0f, 8.0f, shell_row_children, d);
}

typedef struct {
    SettingsDraw *d;
    uint32_t key;
    SettingsSpan label, help;
    uint8_t value;
    uint8_t *changed_out;
    uint8_t *value_out;
} SwitchRow;

static VivaStatus VIVA_CALL switch_row_children(VivaCtx ctx, void *user) {
    SwitchRow *r = user;
    SettingsDraw *d = r->d;
    VivaStr lbl = span_str(d, r->label);
    VivaStr help = span_str(d, r->help);
    if (help.len > 0) {
        VivaStatus rc = viva_tooltip(d->m->call, ctx, 0, help.data, help.len);
        if (rc != VIVA_OK) return rc;
    }
    VivaChoiceArgs a = {.size = sizeof a, .key = r->key, .flags = VIVA_CHOICE_SET_VALUE,
        .value = r->value ? 1 : 0, .label = &lbl,
        .owner = d->m->owner, .generation = d->m->generation};
    VivaChoiceState st = {.size = sizeof st};
    VivaStatus rc = viva_switch(d->m->call, ctx, &a, &st);
    if (rc != VIVA_OK) return rc;
    if (st.flags & VIVA_CHOICE_CHANGED) {
        *r->changed_out = 1;
        *r->value_out = (st.flags & VIVA_CHOICE_CHECKED) ? 1 : 0;
    }
    return draw_help(d, ctx, r->key + 1000, r->label, r->help);
}

static VivaStatus draw_switch_row(SettingsDraw *d, VivaCtx ctx, uint32_t row_key, uint32_t sw_key,
                                  SettingsSpan label, SettingsSpan help, uint8_t value,
                                  uint8_t *changed_out, uint8_t *value_out) {
    SwitchRow r = {d, sw_key, label, help, value, changed_out, value_out};
    // Include Viva's expanded switch hit target, not just the visible track.
    VivaLayoutArgs l = {.size = sizeof l, .mask = VIVA_LAYOUT_MIN_HEIGHT | VIVA_LAYOUT_ITEMS,
        .min_height = 36.0f, .items = VIVA_ALIGN_CENTER};
    VivaStatus rc = viva_layout(d->m->call, ctx, &l);
    if (rc != VIVA_OK) return rc;
    return viva_row(d->m->call, ctx, row_key, 0.0f, 6.0f, switch_row_children, &r);
}

static VivaStatus VIVA_CALL behavior_card_body(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    const SettingsModel *m = d->model;
    SettingsEvents *ev = d->events;
    VivaStatus rc = draw_switch_row(d, ctx, 31, 131, m->shell_integration, m->shell_integration_help,
        m->shell_integration_on, &ev->shell_integration_changed, &ev->shell_integration_on);
    if (rc != VIVA_OK) return rc;
    rc = draw_switch_row(d, ctx, 32, 132, m->click_move, m->click_move_help,
        m->click_move_on, &ev->click_move_changed, &ev->click_move_on);
    if (rc != VIVA_OK) return rc;
    if (m->option_as_meta_offered) {
        rc = draw_switch_row(d, ctx, 33, 133, m->option_as_meta, m->option_as_meta_help,
            m->option_as_meta_on, &ev->option_as_meta_changed, &ev->option_as_meta_on);
        if (rc != VIVA_OK) return rc;
    }
    if (m->ctrl_v_offered) {
        rc = draw_switch_row(d, ctx, 34, 134, m->ctrl_v_paste, m->ctrl_v_paste_help,
            m->ctrl_v_on, &ev->ctrl_v_changed, &ev->ctrl_v_on);
        if (rc != VIVA_OK) return rc;
    }
    return draw_switch_row(d, ctx, 35, 135, m->word_wrap, m->word_wrap_help,
        m->word_wrap_on, &ev->word_wrap_changed, &ev->word_wrap_on);
}

static VivaStatus VIVA_CALL scrollback_row_children(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    const SettingsModel *m = d->model;
    VivaStatus rc = apply_grow_text_layout(d->m, ctx);
    if (rc != VIVA_OK) return rc;
    rc = draw_para(d, ctx, 42, m->scrollback_lines, 12.0f, 0.0f, m->text_color, 0);
    if (rc != VIVA_OK) return rc;

    uint32_t clicked = 0;
    VivaStr less_tip = span_str(d, m->scrollback_less);
    if (less_tip.len > 0) {
        rc = viva_tooltip(d->m->call, ctx, 0, less_tip.data, less_tip.len);
        if (rc != VIVA_OK) return rc;
    }
    rc = viva_button_variant(d->m->call, ctx, 43, VIVA_BUTTON_GHOST, "-", 1, &clicked);
    if (rc != VIVA_OK) return rc;
    if (clicked && m->scrollback_can_less) d->events->scrollback_less_clicked = 1;

    VivaLayoutArgs fl = {.size = sizeof fl, .mask = VIVA_LAYOUT_WIDTH, .width = 90.0f};
    rc = viva_layout(d->m->call, ctx, &fl);
    if (rc != VIVA_OK) return rc;
    VivaStr lbl = span_str(d, m->scrollback_title);
    VivaStr val = span_str(d, m->scrollback_text);
    VivaTextInputArgs ta = {.size = sizeof ta, .key = 44, .flags = 0,
        .label = &lbl, .value = m->scrollback_sync_text ? &val : NULL,
        .owner = d->m->owner, .generation = d->m->generation};
    VivaInputState ist = {.size = sizeof ist};
    rc = viva_text_field(d->m->call, ctx, &ta, &ist);
    if (rc != VIVA_OK) return rc;
    if (ist.flags & VIVA_INPUT_FOCUSED) d->events->scrollback_text_focused = 1;
    if (ist.flags & VIVA_INPUT_CHANGED) d->events->scrollback_text_changed = 1;
    if (ist.flags & VIVA_INPUT_SUBMITTED) d->events->scrollback_text_submitted = 1;
    // An oversized edit is invalid like an empty field. Never commit a numeric prefix.
    if (ist.value.data && ist.value.len > 0 && d->text_out && ist.value.len <= d->text_cap) {
        memcpy(d->text_out, ist.value.data, ist.value.len);
        *d->text_len = ist.value.len;
    }

    clicked = 0;
    VivaStr more_tip = span_str(d, m->scrollback_more);
    if (more_tip.len > 0) {
        rc = viva_tooltip(d->m->call, ctx, 0, more_tip.data, more_tip.len);
        if (rc != VIVA_OK) return rc;
    }
    rc = viva_button_variant(d->m->call, ctx, 45, VIVA_BUTTON_GHOST, "+", 1, &clicked);
    if (rc != VIVA_OK) return rc;
    if (clicked && m->scrollback_can_more) d->events->scrollback_more_clicked = 1;

    clicked = 0;
    VivaStr def_lbl = span_str(d, m->scrollback_default);
    rc = viva_button_variant(d->m->call, ctx, 46, VIVA_BUTTON_GHOST, def_lbl.data, def_lbl.len, &clicked);
    if (rc != VIVA_OK) return rc;
    if (clicked && m->scrollback_can_default) d->events->scrollback_default_clicked = 1;
    return VIVA_OK;
}

static VivaStatus VIVA_CALL scrollback_card_body(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    VivaLayoutArgs l = {.size = sizeof l,
        .mask = VIVA_LAYOUT_HEIGHT | VIVA_LAYOUT_ITEMS | VIVA_LAYOUT_GAP,
        .height = 28.0f, .items = VIVA_ALIGN_CENTER, .gap = 6.0f};
    VivaStatus rc = viva_layout(d->m->call, ctx, &l);
    if (rc != VIVA_OK) return rc;
    return viva_row(d->m->call, ctx, 41, 0.0f, 6.0f, scrollback_row_children, d);
}

typedef struct {
    SettingsDraw *d;
    uint32_t key;
    SettingsSpan label;
    const SettingsSpan *opts;
    uint32_t count;
    int32_t value;
    uint8_t *changed_out;
    int32_t *value_out;
    uint8_t family;
} ChoiceRow;

static VivaStatus font_page_button(SettingsDraw *d, VivaCtx ctx, int delta) {
    const SettingsModel *m = d->model;
    if (delta < 0 ? !m->font_has_previous : !m->font_has_next) return VIVA_OK;
    VivaStr tip = span_str(d, delta < 0 ? m->font_previous : m->font_next);
    VivaStatus rc = viva_tooltip(d->m->call, ctx, 0, tip.data, tip.len);
    if (rc != VIVA_OK) return rc;
    uint32_t clicked = 0;
    rc = viva_button_variant(d->m->call, ctx, delta < 0 ? 82 : 83, VIVA_BUTTON_GHOST,
        delta < 0 ? "‹" : "›", sizeof "‹" - 1, &clicked);
    if (clicked) d->events->font_page_delta = delta;
    return rc;
}

static VivaStatus VIVA_CALL choice_children(VivaCtx ctx, void *user) {
    ChoiceRow *r = user;
    SettingsDraw *d = r->d;
    VivaStatus rc = apply_grow_text_layout(d->m, ctx);
    if (rc != VIVA_OK) return rc;
    rc = draw_para(d, ctx, r->key, r->label, 12.0f, 0.0f, d->model->text_color, 1);
    if (rc != VIVA_OK) return rc;
    if (r->family) {
        rc = font_page_button(d, ctx, -1);
        if (rc != VIVA_OK) return rc;
    }
    if (r->family && r->value >= 0 && (uint32_t)r->value < r->count) {
        VivaStr tip = span_str(d, r->opts[r->value]);
        rc = viva_tooltip(d->m->call, ctx, 0, tip.data, tip.len);
        if (rc != VIVA_OK) return rc;
    }
    VivaLayoutArgs sl = {.size = sizeof sl, .mask = VIVA_LAYOUT_WIDTH, .width = r->family ? 340.0f : 200.0f};
    rc = viva_layout(d->m->call, ctx, &sl);
    if (rc != VIVA_OK) return rc;
    VivaStr opts[256]; // Viva's maximum option count
    if (r->count > sizeof opts / sizeof *opts) return VIVA_ERR_INVALID_ARG;
    for (uint32_t i = 0; i < r->count; i++) opts[i] = span_str(d, r->opts[i]);
    VivaStr lbl = span_str(d, r->label);
    VivaChoiceArgs a = {.size = sizeof a, .key = r->key + 1, .flags = VIVA_CHOICE_SET_VALUE,
        .value = r->value, .label = &lbl, .options = opts, .count = r->count,
        .owner = d->m->owner, .generation = d->m->generation};
    if (r->family && !d->model->fonts_loaded) a.flags |= VIVA_CHOICE_DISABLED;
    VivaChoiceState st = {.size = sizeof st};
    rc = r->family ? viva_combobox(d->m->call, ctx, &a, &st) : viva_select(d->m->call, ctx, &a, &st);
    if (rc != VIVA_OK) return rc;
    if (st.flags & VIVA_CHOICE_CHANGED) {
        *r->changed_out = 1;
        *r->value_out = st.value;
    }
    return r->family ? font_page_button(d, ctx, 1) : VIVA_OK;
}

static VivaStatus field_row(SettingsDraw *d, VivaCtx ctx, uint32_t key, VivaChildren children, void *data) {
    VivaLayoutArgs l = {.size = sizeof l, .mask = VIVA_LAYOUT_HEIGHT | VIVA_LAYOUT_ITEMS,
        .height = 28.0f, .items = VIVA_ALIGN_CENTER};
    VivaStatus rc = viva_layout(d->m->call, ctx, &l);
    if (rc != VIVA_OK) return rc;
    return viva_row(d->m->call, ctx, key, 0.0f, 8.0f, children, data);
}

static VivaStatus VIVA_CALL cursor_card_body(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    const SettingsModel *m = d->model;
    ChoiceRow shape = {d, 53, m->cursor_shape_label, m->cursor_shape_opts, 3,
        m->cursor_shape_index, &d->events->cursor_shape_changed, &d->events->cursor_shape_index, 0};
    VivaStatus rc = field_row(d, ctx, 51, choice_children, &shape);
    if (rc != VIVA_OK) return rc;
    ChoiceRow thick = {d, 55, m->cursor_thickness_label, m->cursor_thickness_opts, 3,
        m->cursor_thickness_index, &d->events->cursor_thickness_changed, &d->events->cursor_thickness_index, 0};
    return field_row(d, ctx, 52, choice_children, &thick);
}

static VivaStatus VIVA_CALL weight_children(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    const SettingsModel *m = d->model;
    VivaStatus rc = draw_para(d, ctx, 71, m->font_weight, 12.0f, 0.0f, m->text_color, 1);
    if (rc != VIVA_OK) return rc;
    rc = draw_help(d, ctx, 72, m->font_weight, m->font_weight_help);
    if (rc != VIVA_OK) return rc;
    rc = apply_grow_text_layout(d->m, ctx);
    if (rc != VIVA_OK) return rc;
    rc = draw_para(d, ctx, 73, (SettingsSpan){0, 0}, 12.0f, 0.0f, m->text_color, 1);
    if (rc != VIVA_OK) return rc;
    VivaLayoutArgs layout = {.size = sizeof layout, .mask = VIVA_LAYOUT_WIDTH, .width = 200.0f};
    rc = viva_layout(d->m->call, ctx, &layout);
    if (rc != VIVA_OK) return rc;
    VivaStr label = span_str(d, m->font_weight), text = span_str(d, m->weight_text);
    VivaTextInputArgs input = {.size = sizeof input, .key = 74, .label = &label,
        .value = m->weight_sync ? &text : NULL, .owner = d->m->owner, .generation = d->m->generation};
    VivaInputState st = {.size = sizeof st};
    rc = viva_text_field(d->m->call, ctx, &input, &st);
    if (rc != VIVA_OK) return rc;
    SettingsEvents *ev = d->events;
    ev->weight_changed = !!(st.flags & VIVA_INPUT_CHANGED);
    ev->weight_focused = !!(st.flags & VIVA_INPUT_FOCUSED);
    ev->weight_submitted = !!(st.flags & VIVA_INPUT_SUBMITTED);
    if (st.value.data && st.value.len <= sizeof ev->weight) {
        memcpy(ev->weight, st.value.data, st.value.len);
        ev->weight_len = st.value.len;
    }
    return VIVA_OK;
}

static VivaStatus VIVA_CALL font_card_body(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    const SettingsModel *m = d->model;
    SettingsEvents *ev = d->events;
    const SettingsSpan *families = d->options + d->shell_count;
    const SettingsSpan *sizes = families + m->family_count;
    ChoiceRow family = {d, 66, m->font_family, families, m->family_count, m->family_index,
        &ev->family_changed, &ev->family_index, 1};
    ChoiceRow size = {d, 68, m->font_size, sizes, m->size_count, m->size_index,
        &ev->size_changed, &ev->size_index, 0};
    ChoiceRow spacing = {d, 75, m->font_spacing, sizes + m->size_count, m->spacing_count, m->spacing_index,
        &ev->spacing_changed, &ev->spacing_index, 0};
    VivaStatus rc = field_row(d, ctx, 61, choice_children, &family);
    if (rc != VIVA_OK) return rc;
    rc = field_row(d, ctx, 62, choice_children, &size);
    if (rc != VIVA_OK) return rc;
    rc = field_row(d, ctx, 63, weight_children, d);
    if (rc != VIVA_OK) return rc;
    rc = field_row(d, ctx, 64, choice_children, &spacing);
    if (rc != VIVA_OK) return rc;
    return draw_switch_row(d, ctx, 65, 165, m->font_ligatures, m->font_ligatures_help,
        m->ligatures_on, &ev->ligatures_changed, &ev->ligatures_on);
}

static VivaStatus VIVA_CALL font_section_children(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    VivaStatus rc = draw_card_header(d, ctx, 600, d->model->font_title, d->model->font_help);
    if (rc != VIVA_OK) return rc;
    return draw_card_box(d, ctx, 60, 4.0f, font_card_body);
}

static VivaStatus VIVA_CALL shell_section_children(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    VivaStatus rc = draw_card_header(d, ctx, 200, d->model->shell_title, d->model->shell_help);
    if (rc != VIVA_OK) return rc;
    return draw_card_box(d, ctx, 21, 4.0f, shell_card_body);
}

static VivaStatus VIVA_CALL behavior_section_children(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    VivaStatus rc = draw_card_header(d, ctx, 300, d->model->behavior_title, (SettingsSpan){0, 0});
    if (rc != VIVA_OK) return rc;
    return draw_card_box(d, ctx, 30, 4.0f, behavior_card_body);
}

static VivaStatus VIVA_CALL scrollback_section_children(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    VivaStatus rc = draw_card_header(d, ctx, 400, d->model->scrollback_title, d->model->scrollback_help);
    if (rc != VIVA_OK) return rc;
    return draw_card_box(d, ctx, 40, 4.0f, scrollback_card_body);
}

static VivaStatus VIVA_CALL cursor_section_children(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    VivaStatus rc = draw_card_header(d, ctx, 500, d->model->cursor_title, d->model->cursor_help);
    if (rc != VIVA_OK) return rc;
    return draw_card_box(d, ctx, 50, 4.0f, cursor_card_body);
}

static VivaStatus draw_section(SettingsDraw *d, VivaCtx ctx, uint32_t key, VivaChildren body) {
    VivaLayoutArgs l = {.size = sizeof l,
        .mask = VIVA_LAYOUT_SHRINK | VIVA_LAYOUT_MIN_WIDTH | VIVA_LAYOUT_ITEMS,
        .shrink = 0.0f, .min_width = 0.0f, .items = VIVA_ALIGN_STRETCH};
    VivaStatus rc = viva_layout(d->m->call, ctx, &l);
    if (rc != VIVA_OK) return rc;
    return viva_column(d->m->call, ctx, key, 0.0f, 6.0f, body, d);
}

static VivaStatus VIVA_CALL scroll_children(VivaCtx ctx, void *user) {
    SettingsDraw *d = user;
    VivaLayoutArgs hl = {.size = sizeof hl,
        .mask = VIVA_LAYOUT_SHRINK | VIVA_LAYOUT_ITEMS | VIVA_LAYOUT_GAP,
        .shrink = 0.0f, .items = VIVA_ALIGN_CENTER, .gap = 8.0f};
    VivaStatus rc = viva_layout(d->m->call, ctx, &hl);
    if (rc != VIVA_OK) return rc;
    rc = viva_row(d->m->call, ctx, 10, 0.0f, 8.0f, header_children, d);
    if (rc != VIVA_OK) return rc;

    rc = draw_section(d, ctx, 20, shell_section_children);
    if (rc != VIVA_OK) return rc;
    if (d->model->family_count) {
        rc = draw_section(d, ctx, 60, font_section_children);
        if (rc != VIVA_OK) return rc;
    }
    rc = draw_section(d, ctx, 30, behavior_section_children);
    if (rc != VIVA_OK) return rc;
    rc = draw_section(d, ctx, 40, scrollback_section_children);
    if (rc != VIVA_OK) return rc;
    return draw_section(d, ctx, 50, cursor_section_children);
}

static VivaStatus declare_settings_on_ui(Motty *m, VivaCtx ctx, const SettingsModel *model,
                                         const char *strings, uint32_t strings_len,
                                         const SettingsSpan *options, uint32_t option_count, uint32_t shell_count,
                                         SettingsEvents *events, char *text_out, uint32_t text_cap,
                                         uint32_t *text_len) {
    uint64_t count = shell_count;
    if (model->family_count) count += (uint64_t)model->family_count + model->size_count + model->spacing_count;
    if (count != option_count) return VIVA_ERR_INVALID_ARG;
    memset(events, 0, sizeof *events);
    *text_len = 0;
    SettingsDraw d = {m, model, strings, strings_len, options, shell_count,
        events, text_out, text_cap, text_len};
    VivaLayoutArgs l = {.size = sizeof l,
        .mask = VIVA_LAYOUT_GROW | VIVA_LAYOUT_SHRINK | VIVA_LAYOUT_MIN_HEIGHT |
                VIVA_LAYOUT_PAD_TOP | VIVA_LAYOUT_PAD_RIGHT | VIVA_LAYOUT_PAD_BOTTOM |
                VIVA_LAYOUT_PAD_LEFT | VIVA_LAYOUT_ITEMS,
        .grow = 1.0f, .shrink = 1.0f, .min_height = 0.0f,
        .pad_top = 20.0f, .pad_right = 24.0f, .pad_bottom = 36.0f, .pad_left = 24.0f,
        .items = VIVA_ALIGN_STRETCH};
    VivaStatus rc = viva_layout(m->call, ctx, &l);
    if (rc != VIVA_OK) return rc;
    VivaScrollArgs sc = {.size = sizeof sc, .key = 1, .flags = VIVA_SCROLL_FLAG_SCROLLBARS,
        .direction = VIVA_SCROLL_DIRECTION_VERTICAL, .grow = 1.0f, .gap = 14.0f,
        .children = scroll_children, .user = &d};
    VivaScrollState st = {.size = sizeof st};
    return viva_scroll(m->call, ctx, &sc, &st);
}

VivaStatus declare_settings(Motty *m, VivaCtx ctx, const SettingsModel *model,
                            const char *strings, uint32_t strings_len,
                            const SettingsSpan *options, uint32_t option_count, uint32_t shell_count,
                            SettingsEvents *events, char *text_out, uint32_t text_cap,
                            uint32_t *text_len) {
    return TO_HOST(m, declare_settings_on_ui(m, ctx, model, strings, strings_len,
        options, option_count, shell_count, events, text_out, text_cap, text_len));
}
