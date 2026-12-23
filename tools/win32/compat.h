/* Copyright 2026 ZokasTech
   SPDX-License-Identifier: Apache-2.0
   Déclarations de Windows 10 absentes de mingw-w64 (Ubuntu 24.04), utiles à llama.cpp. */
#ifndef COLOSSE_COMPAT_H
#define COLOSSE_COMPAT_H
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#ifndef THREAD_POWER_THROTTLING_CURRENT_VERSION
#define THREAD_POWER_THROTTLING_CURRENT_VERSION 1
#define THREAD_POWER_THROTTLING_EXECUTION_SPEED 0x1
typedef struct { ULONG Version, ControlMask, StateMask; } THREAD_POWER_THROTTLING_STATE;
#endif
#endif
