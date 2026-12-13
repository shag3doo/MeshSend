// ignore_for_file: camel_case_types, non_constant_identifier_names, unused_field

// AUTO-GENERATED-COMPATIBLE FFI BINDINGS FOR bin/libmeshsend.h
// Regenerate anytime with: dart run ffigen --config ffigen.yaml

import 'dart:ffi' as ffi;

typedef meshsend_progress_cb =
    ffi.Pointer<ffi.NativeFunction<ffi.Void Function(ffi.Pointer<ffi.Char>)>>;

class MeshSendBindings {
  final ffi.Pointer<T> Function<T extends ffi.NativeType>(String symbolName)
      _lookup;

  MeshSendBindings(ffi.DynamicLibrary dynamicLibrary)
      : _lookup = dynamicLibrary.lookup;

  MeshSendBindings.fromLookup(
    ffi.Pointer<T> Function<T extends ffi.NativeType>(String symbolName) lookup,
  ) : _lookup = lookup;

  ffi.Pointer<ffi.Char> meshsend_start(
    ffi.Pointer<ffi.Char> configPath,
    int enableTailcat,
  ) {
    return _meshsend_start(configPath, enableTailcat);
  }

  late final _meshsend_startPtr = _lookup<
      ffi.NativeFunction<
          ffi.Pointer<ffi.Char> Function(
              ffi.Pointer<ffi.Char>, ffi.Int)>>('meshsend_start');
  late final _meshsend_start = _meshsend_startPtr
      .asFunction<ffi.Pointer<ffi.Char> Function(ffi.Pointer<ffi.Char>, int)>();

  void meshsend_stop() {
    return _meshsend_stop();
  }

  late final _meshsend_stopPtr =
      _lookup<ffi.NativeFunction<ffi.Void Function()>>('meshsend_stop');
  late final _meshsend_stop = _meshsend_stopPtr.asFunction<void Function()>();

  ffi.Pointer<ffi.Char> meshsend_list_peers() {
    return _meshsend_list_peers();
  }

  late final _meshsend_list_peersPtr =
      _lookup<ffi.NativeFunction<ffi.Pointer<ffi.Char> Function()>>(
          'meshsend_list_peers');
  late final _meshsend_list_peers =
      _meshsend_list_peersPtr.asFunction<ffi.Pointer<ffi.Char> Function()>();

  ffi.Pointer<ffi.Char> meshsend_set_output_dir(ffi.Pointer<ffi.Char> dir) {
    return _meshsend_set_output_dir(dir);
  }

  late final _meshsend_set_output_dirPtr = _lookup<
      ffi.NativeFunction<
          ffi.Pointer<ffi.Char> Function(
              ffi.Pointer<ffi.Char>)>>('meshsend_set_output_dir');
  late final _meshsend_set_output_dir = _meshsend_set_output_dirPtr
      .asFunction<ffi.Pointer<ffi.Char> Function(ffi.Pointer<ffi.Char>)>();

  ffi.Pointer<ffi.Char> meshsend_set_pin(ffi.Pointer<ffi.Char> pin) {
    return _meshsend_set_pin(pin);
  }

  late final _meshsend_set_pinPtr = _lookup<
      ffi.NativeFunction<
          ffi.Pointer<ffi.Char> Function(
              ffi.Pointer<ffi.Char>)>>('meshsend_set_pin');
  late final _meshsend_set_pin = _meshsend_set_pinPtr
      .asFunction<ffi.Pointer<ffi.Char> Function(ffi.Pointer<ffi.Char>)>();

  ffi.Pointer<ffi.Char> meshsend_poll_received_text() {
    return _meshsend_poll_received_text();
  }

  late final _meshsend_poll_received_textPtr =
      _lookup<ffi.NativeFunction<ffi.Pointer<ffi.Char> Function()>>(
          'meshsend_poll_received_text');
  late final _meshsend_poll_received_text = _meshsend_poll_received_textPtr
      .asFunction<ffi.Pointer<ffi.Char> Function()>();

  ffi.Pointer<ffi.Char> meshsend_poll_file_events() {
    return _meshsend_poll_file_events();
  }

  late final _meshsend_poll_file_eventsPtr =
      _lookup<ffi.NativeFunction<ffi.Pointer<ffi.Char> Function()>>(
          'meshsend_poll_file_events');
  late final _meshsend_poll_file_events = _meshsend_poll_file_eventsPtr
      .asFunction<ffi.Pointer<ffi.Char> Function()>();

  void meshsend_cancel_send() {
    return _meshsend_cancel_send();
  }

  late final _meshsend_cancel_sendPtr =
      _lookup<ffi.NativeFunction<ffi.Void Function()>>('meshsend_cancel_send');
  late final _meshsend_cancel_send =
      _meshsend_cancel_sendPtr.asFunction<void Function()>();

  ffi.Pointer<ffi.Char> meshsend_send(
    ffi.Pointer<ffi.Char> sessionID,
    ffi.Pointer<ffi.Char> filesJSON,
    ffi.Pointer<ffi.Char> targetsJSON,
    ffi.Pointer<ffi.Char> pin,
    meshsend_progress_cb cb,
  ) {
    return _meshsend_send(sessionID, filesJSON, targetsJSON, pin, cb);
  }

  late final _meshsend_sendPtr = _lookup<
      ffi.NativeFunction<
          ffi.Pointer<ffi.Char> Function(
            ffi.Pointer<ffi.Char>,
            ffi.Pointer<ffi.Char>,
            ffi.Pointer<ffi.Char>,
            ffi.Pointer<ffi.Char>,
            meshsend_progress_cb,
          )>>('meshsend_send');
  late final _meshsend_send = _meshsend_sendPtr.asFunction<
      ffi.Pointer<ffi.Char> Function(
        ffi.Pointer<ffi.Char>,
        ffi.Pointer<ffi.Char>,
        ffi.Pointer<ffi.Char>,
        ffi.Pointer<ffi.Char>,
        meshsend_progress_cb,
      )>();

  ffi.Pointer<ffi.Char> meshsend_send_text(
    ffi.Pointer<ffi.Char> text,
    ffi.Pointer<ffi.Char> targetsJSON,
    ffi.Pointer<ffi.Char> pin,
  ) {
    return _meshsend_send_text(text, targetsJSON, pin);
  }

  late final _meshsend_send_textPtr = _lookup<
      ffi.NativeFunction<
          ffi.Pointer<ffi.Char> Function(
            ffi.Pointer<ffi.Char>,
            ffi.Pointer<ffi.Char>,
            ffi.Pointer<ffi.Char>,
          )>>('meshsend_send_text');
  late final _meshsend_send_text = _meshsend_send_textPtr.asFunction<
      ffi.Pointer<ffi.Char> Function(
        ffi.Pointer<ffi.Char>,
        ffi.Pointer<ffi.Char>,
        ffi.Pointer<ffi.Char>,
      )>();

  void meshsend_free_string(ffi.Pointer<ffi.Char> s) {
    return _meshsend_free_string(s);
  }

  late final _meshsend_free_stringPtr =
      _lookup<ffi.NativeFunction<ffi.Void Function(ffi.Pointer<ffi.Char>)>>(
          'meshsend_free_string');
  late final _meshsend_free_string =
      _meshsend_free_stringPtr.asFunction<void Function(ffi.Pointer<ffi.Char>)>();
}
