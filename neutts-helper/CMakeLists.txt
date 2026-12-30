cmake_minimum_required(VERSION 3.20)
if(APPLE AND NOT DEFINED CMAKE_OSX_DEPLOYMENT_TARGET)
    set(CMAKE_OSX_DEPLOYMENT_TARGET "15.0" CACHE STRING "")
endif()

project(audiosmith-neutts LANGUAGES C CXX)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

set(NEUTTS_RUNTIME_DIR "" CACHE PATH "Path to upstream neuphonic/neutts runtime/ directory")
if(NOT NEUTTS_RUNTIME_DIR OR NOT EXISTS "${NEUTTS_RUNTIME_DIR}/CMakeLists.txt")
    message(FATAL_ERROR "Set -DNEUTTS_RUNTIME_DIR=/path/to/neutts/runtime")
endif()

# Enforce zero-telemetry, static library, CN+JP text front-end options.
set(NEUTTS_TELEMETRY_DEFAULT "-1" CACHE STRING "Telemetry permanently disabled" FORCE)
set(NEUTTS_TELEMETRY_URL "" CACHE STRING "Telemetry URL permanently empty" FORCE)
set(NEUTTS_OFFICIAL_BUILD OFF CACHE BOOL "" FORCE)
set(NEUTTS_CLI OFF CACHE BOOL "" FORCE)
set(NEUTTS_SHARED OFF CACHE BOOL "" FORCE)
set(NEUTTS_TESTS OFF CACHE BOOL "" FORCE)
set(NEUTTS_CHINESE ON CACHE BOOL "" FORCE)
set(NEUTTS_JAPANESE ON CACHE BOOL "" FORCE)

add_subdirectory("${NEUTTS_RUNTIME_DIR}" "${CMAKE_CURRENT_BINARY_DIR}/neutts-runtime")

# Exclude Apple's Objective-C telemetry uploader TU altogether and supply a
# no-op stub for its sole external symbol (nt_telemetry_platform_start). This
# ensures no telemetry endpoints, cache names, or NSURLSession code can survive
# in the binary at any optimisation level.
if(APPLE)
    get_target_property(_neutts_srcs neutts SOURCES)
    list(LENGTH _neutts_srcs _neutts_srcs_before)
    list(FILTER _neutts_srcs EXCLUDE REGEX "telemetry_apple\\.m$")
    list(LENGTH _neutts_srcs _neutts_srcs_after)
    if(NOT _neutts_srcs_after LESS _neutts_srcs_before)
        message(FATAL_ERROR "Expected telemetry_apple.m to be removed from neutts SOURCES (before=${_neutts_srcs_before}, after=${_neutts_srcs_after})")
    endif()
    set_target_properties(neutts PROPERTIES SOURCES "${_neutts_srcs}")
    target_sources(neutts PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}/telemetry_stub.c")
endif()

add_executable(audiosmith-neutts main.cpp)
target_link_libraries(audiosmith-neutts PRIVATE neutts)

if(APPLE)
    target_link_libraries(audiosmith-neutts PRIVATE
        "-framework Accelerate"
        "-framework CoreML"
        "-framework Foundation"
        "-framework CoreFoundation"
        "-framework CoreVideo"
        "-framework Security")
    target_link_options(audiosmith-neutts PRIVATE -Wl,-dead_strip)
elseif(NOT MSVC)
    target_link_options(audiosmith-neutts PRIVATE -Wl,--gc-sections)
endif()

if(NOT MSVC)
    target_compile_options(audiosmith-neutts PRIVATE
        -Wall -Wextra
        "-ffile-prefix-map=${CMAKE_CURRENT_SOURCE_DIR}/="
        "-fmacro-prefix-map=${CMAKE_CURRENT_SOURCE_DIR}/=")
endif()
