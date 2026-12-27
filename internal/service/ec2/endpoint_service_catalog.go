package ec2

// The catalog of the endpoint services of AWS, as the table of
// https://docs.aws.amazon.com/vpc/latest/privatelink/aws-services-privatelink-support.html
// lists them. Names fixed to one region or one cell are left out.

// interfaceServices are the services of interface endpoints named
// "com.amazonaws.<region>.<service>".
const interfaceServices = `
access-analyzer access-analyzer-fips account acm acm-fips acm-pca acm-pca-fips agreement-marketplace
airflow.api airflow.api-fips airflow.env airflow.env-fips airflow.ops analytics-omics analytics-omics-fips
apigateway app-integrations appconfig appconfig-fips appconfigdata appconfigdata-fips application-autoscaling
application-signals applicationinsights appmesh appmesh-envoy-management apprunner apprunner.requests
appstream.api appstream.streaming appsync-api apptest aps aps-workspaces arsenal-discovery assurance athena
auditmanager autoscaling autoscaling-fips autoscaling-plans awsconnector b2bi backup backup-gateway batch
bcm-pricing-calculator bedrock bedrock-agent bedrock-agent-runtime bedrock-agentcore
bedrock-agentcore-control bedrock-data-automation bedrock-data-automation-fips
bedrock-data-automation-runtime bedrock-data-automation-runtime-fips bedrock-runtime billing billingconductor
braket cases cassandra cassandra-fips ce chime-sdk-voice cleanrooms cleanrooms-fips cleanrooms-ml
cloudcontrolapi cloudcontrolapi-fips clouddirectory cloudformation cloudformation-fips cloudhsmv2 cloudtrail
codeartifact.api codeartifact.repositories codebuild codebuild-fips codecommit codecommit-fips
codeconnections.api codedeploy codedeploy-commands-secure codedeploy-fips codeguru-profiler codeguru-reviewer
codepipeline codestar-connections.api codewhisperer comprehend comprehend-fips comprehendmedical
compute-optimizer config config-fips connect connect-campaigns connect-fips console context
control-storage-omics control-storage-omics-fips controlcatalog controltower controltower-fips
cost-optimization-hub data-servicediscovery data-servicediscovery-fips databrew databrew-fips dataexchange
datasync datazone datazone-fips deadline.management deadline.scheduling detective detective-fips
deviceadvisor.iot devops-guru dicom-medical-imaging directconnect directconnect-fips discovery
discovery-marketplace dlm dlm-fips dms dms-fips drs ds ds-data ds-data-fips dsql dynamodb dynamodb-fips
dynamodb-streams ebs ebs-fips ec2 ec2-fips ec2messages ecr.api ecr.dkr ecs ecs-agent ecs-telemetry eks
eks-auth eks-fips eks-mcp eks-proxy elasticache elasticache-fips elasticbeanstalk elasticbeanstalk-health
elasticfilesystem elasticfilesystem-fips elasticloadbalancing elasticmapreduce elasticmapreduce-fips
email-smtp emr-containers emr-dashboard emr-serverless emr-serverless-services.livy emr-serverless.dashboard
emrwal.prod entityresolution entityresolution-fips events events-fips evs evs-fips execute-api finspace
finspace-api fis fis-fips fms fms-fips forecast forecast-fips forecastquery forecastquery-fips frauddetector
freetier fsx fsx-fips gamelift gameliftstreams geo.geofencing geo.maps geo.metadata geo.places geo.routes
geo.tracking git-codecommit git-codecommit-fips glue glue.dashboard grafana grafana-workspace greengrass
groundstation groundstation-fips guardduty guardduty-data guardduty-data-fips guardduty-fips healthlake
highlander identity-chime identity-chime-fips identitystore imagebuilder inspector-scan inspector-scan-fips
inspector2 inspector2-fips internetmonitor internetmonitor-fips iot-fips.api iot-fips.tunneling.api
iot-fips.tunneling.data iot.api iot.credentials iot.data iot.tunneling.api iot.tunneling.data iotfleetwise
iotmanagedintegrations-fips.api iotmanagedintegrations.api iotsitewise.api iotsitewise.data iottwinmaker.api
iottwinmaker.data iotwireless.api ivs.contribute kafka kafka-fips kendra kinesis-firehose kinesis-streams
kinesis-streams-fips kinesisanalytics kinesisanalytics-fips kms kms-fips lakeformation lambda lambda-microvm
launchwizard license-manager license-manager-fips license-manager-linux-subscriptions
license-manager-linux-subscriptions-fips license-manager-user-subscriptions
license-manager-user-subscriptions-fips lightsail logs lorawan.cups lorawan.lns m2 macie2 macie2-fips
mail-manager mail-manager-fips mail-manager-smtp.auth.fips mail-manager-smtp.open.fips
managedblockchain-query managedblockchain.bitcoin.mainnet managedblockchain.bitcoin.testnet
media-pipelines-chime media-pipelines-chime-fips mediaconnect mediaconvert mediaconvert-fips medical-imaging
meetings-chime memory-db memorydb-fips messaging-chime messaging-chime-fips metering-marketplace mgn
migrationhub-orchestrator migrationhub-strategy models-v2-lex monitoring mq mq-fips neptune-graph
neptune-graph-data neptune-graph-fips network-firewall network-firewall-fips networkflowmonitor
networkflowmonitorreports networkmanager networkmonitor notifications notifications-contacts oam
observabilityadmin oidc-eks organizations organizations-fips osis outposts payment-cryptography.controlplane
payment-cryptography.dataplane pca-connector-ad pca-connector-scep pcs pcs-fips personalize
personalize-events personalize-runtime pi pi-fips pinpoint pinpoint-sms-voice-v2 pipes pipes-data pipes-fips
polly polly-fips pricing.api profile proton q qapps quicksight-website ram ram-fips rbin rbin-fips rds
rds-data rds-fips redshift redshift-data redshift-data-fips redshift-fips redshift-serverless
redshift-serverless-fips refactor-spaces rekognition rekognition-fips repostspace resource-explorer-2
resource-explorer-2-fips resource-groups resource-groups-fips rolesanywhere rolesanywhere-fips
route53profiles rum rum-dataplane runtime-medical-imaging runtime-v2-lex s3 s3-fips s3-outposts s3tables
sagemaker-data-science-assistant sagemaker.api sagemaker.api-fips sagemaker.featurestore-runtime
sagemaker.featurestore-runtime-fips sagemaker.metrics sagemaker.runtime sagemaker.runtime-fips scheduler
schemas scn secretsmanager securityagent securityhub securityhub-fips securitylake securitylake-fips
serverlessrepo service.user-subscriptions servicecatalog servicecatalog-appregistry servicediscovery
servicediscovery-fips servicequotas signin signin-v2 snow-device-management sns social-messaging
social-messaging-fips sqs sqs-fips ssm ssm-contacts ssm-incidents ssm-incidents-fips ssm-quicksetup ssm-sap
ssm-sap-fips ssmmessages sso sso-oauth sso.portal sso.portal.app states storage-omics storagegateway
streaming-rekognition streaming-rekognition-fips sts sts-fips swf swf-fips sync-states synthetics
synthetics-fips tagging tags-omics tags-omics-fips tax textract textract-fips thinclient.api
timestream-influxdb timestream-influxdb-fips tnb transcribe transcribe-fips transcribestreaming transfer
transform transform-custom translate trustedadvisor verifiedpermissions verifiedpermissions-fips voiceid
vpc-lattice wafv2 wafv2-fips wellarchitected wisdom workflows-omics workflows-omics-fips workmail
workmailmessageflow workspaces workspaces-web workspaces-web-fips xray`

// regionalServicePatterns are the services of interface endpoints whose names
// start otherwise, with "%s" for the region.
var regionalServicePatterns = []string{
	"aws.api.%s.bcm-data-exports",
	"aws.api.%s.kendra-ranking",
	"aws.api.%s.qbusiness",
	"aws.sagemaker.%s.experiments",
	"aws.sagemaker.%s.notebook",
	"aws.sagemaker.%s.partner-app",
	"aws.sagemaker.%s.studio",
}

// globalServices are the services of interface endpoints whose names have no
// region.
var globalServices = []string{
	"com.amazonaws.cloudfront",
	"com.amazonaws.iam",
	"com.amazonaws.route53",
	"com.amazonaws.s3-global.accesspoint",
	"com.amazonaws.savingsplans",
}

// The services the China regions name "cn.com.amazonaws.<region>.<service>",
// as the AWS CDK lists them in
// https://github.com/aws/aws-cdk/blob/main/packages/aws-cdk-lib/aws-ec2/lib/vpc-endpoint.ts
const chinaServices = `
application-autoscaling appmesh-envoy-management athena autoscaling awsconnector backup batch cassandra
cloudcontrolapi cloudformation codedeploy-commands-secure databrew dms ebs ec2 ecr.api ecr.dkr eks elasticache
elasticbeanstalk elasticfilesystem elasticfilesystem-fips emr-containers execute-api fsx imagebuilder iot.data
kinesis-streams lambda license-manager monitoring rds redshift redshift-data s3 sagemaker.api
sagemaker.featurestore-runtime sagemaker.runtime securityhub servicecatalog sms sqs states sts sync-states
synthetics transcribe transcribestreaming transfer xray`

// chinaRegionServices are the services one China region adds to chinaServices.
var chinaRegionServices = map[string][]string{
	"cn-north-1":     {"iotsitewise.api", "iotsitewise.data"},
	"cn-northwest-1": {"account", "polly", "workspaces"},
}
