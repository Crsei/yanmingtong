-- +goose Up
CREATE INDEX pub_orders_binding_created ON pub_orders(binding_id,created_at DESC,id DESC);
CREATE INDEX pub_orders_binding_offer_created ON pub_orders(binding_id,offer_id,created_at DESC,id DESC);
CREATE INDEX pub_events_order_outcome ON pub_payment_events(order_id,(kind='payment_intent.canceled') DESC,provider_created DESC,received_at DESC,id DESC);

-- +goose Down
DROP INDEX pub_events_order_outcome, pub_orders_binding_offer_created, pub_orders_binding_created;
