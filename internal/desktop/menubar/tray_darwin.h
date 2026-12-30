#ifndef OPENMAILX_MENUBAR_H
#define OPENMAILX_MENUBAR_H

#include <stddef.h>

void openmailx_menubar_install(
    const void *icon_bytes,
    size_t icon_length,
    const char *tooltip
);
void openmailx_menubar_set_unread(int count);
void openmailx_menubar_remove(void);

#endif
