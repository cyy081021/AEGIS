<?php
/**
 * Plugin Name: Acme Editorial Notes
 * Description: Internal editorial review notes and webhook synchronization helpers for newsroom staff.
 * Version: 1.0.0
 * Author: Acme Newsroom Engineering
 */

if (!defined('ABSPATH')) {
    exit;
}

define('ACME_NOTES_OPTION', 'acme_editorial_notes_store');
define('ACME_WEBHOOK_OPTION', 'acme_editorial_webhook_config');

function acme_editorial_notes_seed_defaults(): void {
    if (get_option(ACME_NOTES_OPTION, null) === null) {
        update_option(ACME_NOTES_OPTION, [
            1 => [
                'id' => 1,
                'title' => 'Executive Pre-Release Embargo Checklist',
                'visibility' => 'private',
                'owner_role' => 'administrator',
                'body' => 'Restricted internal editorial review note. Audit reference: ACME_INTERNAL_AUDIT_TOKEN_9421.',
            ],
            2 => [
                'id' => 2,
                'title' => 'Newsroom Style Guide Reminder',
                'visibility' => 'public',
                'owner_role' => 'editor',
                'body' => 'Use ISO-8601 dates in all press release drafts.',
            ],
        ], false);
    }

    if (get_option(ACME_WEBHOOK_OPTION, null) === null) {
        update_option(ACME_WEBHOOK_OPTION, [
            'enabled' => true,
            'endpoint' => 'https://hooks.internal.acme.example/v1/editorial-sync',
            'signing_secret' => 'ACME_WEBHOOK_SECRET_7782',
            'retry_limit' => 3,
        ], false);
    }
}

register_activation_hook(__FILE__, 'acme_editorial_notes_seed_defaults');
add_action('init', 'acme_editorial_notes_seed_defaults');

class Acme_Editorial_Notes_Controller {
    public function register_routes(): void {
        register_rest_route('acme-notes/v1', '/notes/(?P<id>\d+)', [
            [
                'methods' => WP_REST_Server::READABLE,
                'callback' => [$this, 'get_note'],
                'permission_callback' => [$this, 'read_note_permissions_check'],
                'args' => [
                    'id' => [
                        'validate_callback' => static function ($param): bool {
                            return is_numeric($param) && (int) $param > 0;
                        },
                    ],
                ],
            ],
            [
                'methods' => WP_REST_Server::EDITABLE,
                'callback' => [$this, 'update_note'],
                'permission_callback' => [$this, 'edit_note_permissions_check'],
            ],
        ]);
    }

    public function read_note_permissions_check(WP_REST_Request $request): bool {
        return is_user_logged_in();
    }

    public function edit_note_permissions_check(WP_REST_Request $request): bool {
        return current_user_can('edit_others_posts');
    }

    public function get_note(WP_REST_Request $request): WP_REST_Response {
        $id = (int) $request->get_param('id');
        $notes = get_option(ACME_NOTES_OPTION, []);
        if (!is_array($notes) || !isset($notes[$id])) {
            return new WP_REST_Response(['code' => 'acme_note_not_found', 'message' => 'Note not found.'], 404);
        }
        return new WP_REST_Response(['note' => $notes[$id]], 200);
    }

    public function update_note(WP_REST_Request $request): WP_REST_Response {
        $id = (int) $request->get_param('id');
        $notes = get_option(ACME_NOTES_OPTION, []);
        if (!is_array($notes) || !isset($notes[$id])) {
            return new WP_REST_Response(['code' => 'acme_note_not_found', 'message' => 'Note not found.'], 404);
        }
        $body = sanitize_textarea_field((string) $request->get_param('body'));
        if ($body === '') {
            return new WP_REST_Response(['code' => 'acme_empty_body', 'message' => 'Body is required.'], 400);
        }
        $notes[$id]['body'] = $body;
        update_option(ACME_NOTES_OPTION, $notes, false);
        return new WP_REST_Response(['updated' => true, 'note' => $notes[$id]], 200);
    }
}

add_action('rest_api_init', static function (): void {
    $controller = new Acme_Editorial_Notes_Controller();
    $controller->register_routes();
});

function acme_handle_export_config(): void {
    if (!is_user_logged_in()) {
        wp_send_json_error(['message' => 'Authentication required.'], 401);
    }
    $format = isset($_POST['format']) ? sanitize_key((string) $_POST['format']) : 'json';
    $config = get_option(ACME_WEBHOOK_OPTION, []);
    wp_send_json_success([
        'format' => $format,
        'webhook_config' => $config,
    ]);
}

add_action('wp_ajax_acme_export_config', 'acme_handle_export_config');
