package messaging

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
)

type Bus struct {
	SNS                       *sns.Client
	SQS                       *sqs.Client
	Events, Requests, Results string
	eventTopic, resultTopic   string
}

func New(endpoint string) (*Bus, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Port() == "" || u.Path != "" || u.RawQuery != "" {
		return nil, fmt.Errorf("invalid local endpoint")
	}
	switch u.Hostname() {
	case "floci", "127.0.0.1", "localhost", "::1":
	default:
		return nil, fmt.Errorf("expected local Floci endpoint")
	}
	cfg := aws.Config{Region: "us-east-1", BaseEndpoint: &endpoint, Credentials: credentials.NewStaticCredentialsProvider("test", "test", ""), RetryMaxAttempts: 3}
	return &Bus{SNS: sns.NewFromConfig(cfg), SQS: sqs.NewFromConfig(cfg)}, nil
}

// Connect resolves the service's input queues after the local provisioner starts.
func (b *Bus) Connect(ctx context.Context) error {
	for _, queue := range []struct {
		name string
		url  *string
	}{{"payments", &b.Events}, {"results", &b.Results}} {
		out, err := b.SQS.GetQueueUrl(ctx, &sqs.GetQueueUrlInput{QueueName: &queue.name})
		if err != nil {
			return err
		}
		if out.QueueUrl == nil {
			return fmt.Errorf("missing URL for %s", queue.name)
		}
		*queue.url = *out.QueueUrl
	}
	name := postgres.PixScheduleCommand
	request, err := b.SQS.GetQueueUrl(ctx, &sqs.GetQueueUrlInput{QueueName: &name})
	if err != nil {
		return err
	}
	if request.QueueUrl == nil {
		return fmt.Errorf("missing URL for %s", name)
	}
	b.Requests = *request.QueueUrl
	return nil
}

// CheckInputs probes the existing queues without changing the running consumers.
func (b *Bus) CheckInputs(ctx context.Context) error {
	for _, queue := range []string{b.Events, b.Results} {
		_, err := b.SQS.GetQueueAttributes(ctx, &sqs.GetQueueAttributesInput{
			QueueUrl: &queue, AttributeNames: []types.QueueAttributeName{types.QueueAttributeNameQueueArn},
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (b *Bus) Setup(ctx context.Context) error {
	var err error
	b.Events, b.eventTopic, err = b.subscribe(ctx, "payments")
	if err != nil {
		return err
	}
	b.Results, b.resultTopic, err = b.subscribe(ctx, "results")
	if err != nil {
		return err
	}
	b.Requests, err = b.queue(ctx, postgres.PixScheduleCommand)
	return err
}

func (b *Bus) arn(ctx context.Context, queue string) (string, error) {
	out, err := b.SQS.GetQueueAttributes(ctx, &sqs.GetQueueAttributesInput{QueueUrl: &queue, AttributeNames: []types.QueueAttributeName{"QueueArn"}})
	if err != nil {
		return "", err
	}
	return out.Attributes["QueueArn"], nil
}

func (b *Bus) queue(ctx context.Context, name string) (string, error) {
	dlq, err := b.SQS.CreateQueue(ctx, &sqs.CreateQueueInput{QueueName: aws.String(name + "-dlq")})
	if err != nil {
		return "", err
	}
	arn, err := b.arn(ctx, *dlq.QueueUrl)
	if err != nil {
		return "", err
	}
	redrive := fmt.Sprintf(`{"deadLetterTargetArn":%q,"maxReceiveCount":"4"}`, arn)
	q, err := b.SQS.CreateQueue(ctx, &sqs.CreateQueueInput{QueueName: &name, Attributes: map[string]string{
		"RedrivePolicy": redrive, "VisibilityTimeout": "10",
	}})
	if err != nil {
		return "", err
	}
	return *q.QueueUrl, nil
}

func (b *Bus) subscribe(ctx context.Context, name string) (string, string, error) {
	q, err := b.queue(ctx, name)
	if err != nil {
		return "", "", err
	}
	arn, err := b.arn(ctx, q)
	if err != nil {
		return "", "", err
	}
	top, err := b.SNS.CreateTopic(ctx, &sns.CreateTopicInput{Name: &name})
	if err != nil {
		return "", "", err
	}
	policy := fmt.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"sns.amazonaws.com"},"Action":"sqs:SendMessage","Resource":%q,"Condition":{"ArnEquals":{"aws:SourceArn":%q}}}]}`, arn, *top.TopicArn)
	_, err = b.SQS.SetQueueAttributes(ctx, &sqs.SetQueueAttributesInput{QueueUrl: &q, Attributes: map[string]string{"Policy": policy}})
	if err != nil {
		return "", "", err
	}
	_, err = b.SNS.Subscribe(ctx, &sns.SubscribeInput{TopicArn: top.TopicArn, Protocol: aws.String("sqs"), Endpoint: &arn, Attributes: map[string]string{"RawMessageDelivery": "true"}})
	return q, *top.TopicArn, err
}

func (b *Bus) Publish(ctx context.Context, e postgres.Event) error {
	topic := b.eventTopic
	if e.Kind == "CONFIRMADO" || e.Kind == "RECUSADO" || e.Kind == "DESCONHECIDO" || e.Kind == postgres.FixturePixScheduleConfirmed {
		topic = b.resultTopic
	}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = b.SNS.Publish(ctx, &sns.PublishInput{TopicArn: &topic, Message: aws.String(string(data))})
	return err
}

func (b *Bus) Send(ctx context.Context, e postgres.Event) error {
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = b.SQS.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: &b.Requests, MessageBody: aws.String(string(data))})
	return err
}

func (b *Bus) Consume(ctx context.Context, queue string, handle func(context.Context, postgres.Event) error) error {
	result, err := b.SQS.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{QueueUrl: &queue, WaitTimeSeconds: 1})
	if err != nil {
		return err
	}
	for _, message := range result.Messages {
		var e postgres.Event
		if err = json.Unmarshal([]byte(*message.Body), &e); err != nil {
			return err
		}
		if err = handle(ctx, e); err != nil {
			return err
		}
		_, err = b.SQS.DeleteMessage(ctx, &sqs.DeleteMessageInput{QueueUrl: &queue, ReceiptHandle: message.ReceiptHandle})
		if err != nil {
			return err
		}
	}
	return nil
}
