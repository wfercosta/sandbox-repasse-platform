//go:build integration

package component

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
)

func TestRedeliveryAndDeadLetter(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	bus, _ := queues(t)
	check(t, bus.Setup(ctx))
	requests, err := bus.SQS.GetQueueUrl(ctx, &sqs.GetQueueUrlInput{
		QueueName: aws.String("gateway-financeiro-cmd-agendar-transferencia-pix"),
	})
	check(t, err)
	if aws.ToString(requests.QueueUrl) != bus.Requests {
		t.Fatal("Pix command is routed to an unexpected queue")
	}
	check(t, bus.Publish(ctx, postgres.Event{Kind: "split", ID: "bad"}))
	dlq, err := bus.SQS.GetQueueUrl(ctx, &sqs.GetQueueUrlInput{QueueName: aws.String("payments-dlq")})
	check(t, err)
	var deliveries int
	for {
		messages, err := bus.SQS.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{QueueUrl: &bus.Events, WaitTimeSeconds: 1})
		check(t, err)
		if len(messages.Messages) == 0 {
			break
		}
		deliveries++
		// Expire visibility immediately to exercise redelivery without sleeping.
		_, err = bus.SQS.ChangeMessageVisibility(ctx, &sqs.ChangeMessageVisibilityInput{
			QueueUrl: &bus.Events, ReceiptHandle: messages.Messages[0].ReceiptHandle, VisibilityTimeout: 0,
		})
		check(t, err)
	}
	failed, err := bus.SQS.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{QueueUrl: dlq.QueueUrl, WaitTimeSeconds: 3})
	check(t, err)
	if deliveries != 4 || len(failed.Messages) != 1 {
		t.Fatalf("%d deliveries, %d dead letters", deliveries, len(failed.Messages))
	}
}
