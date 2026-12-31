#ifndef OPENMAILX_MENUBAR_H
#define OPENMAILX_MENUBAR_H

#include <stddef.h>

void openmailx_menubar_install(
    const void *icon_bytes,
    size_t icon_length,
    const char *tooltip,
    const char *show_label,
    const char *hide_label,
    const char *quit_label
);
void openmailx_menubar_set_unread(int count, const char *tooltip);
void openmailx_menubar_remove(void);

#endif
